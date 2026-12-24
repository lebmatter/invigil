// How the webcam recording steps down on a computer that cannot keep up
// (static/js/recordingQuality.js), on its own: what the exam page reports
// at each 10-second cut goes in, the level for the next chunk comes out.
// 42-exam-rules has the exam page doing it.
describe("recording quality", () => {
  // load opens a page with recordingQuality.js and yields a maker of
  // controllers for a computer with the given cores and memory.
  const load = () =>
    cy.visit("/login").then(
      (win) =>
        new Cypress.Promise((resolve, reject) => {
          const script = win.document.createElement("script");
          script.src = "/static/js/recordingQuality.js";
          script.onerror = () => reject(new Error("recordingQuality.js did not load"));
          script.onload = () => {
            const make = (nav = { hardwareConcurrency: 8, deviceMemory: 8 }, doc = { hidden: false }) => {
              const changes = [];
              const document = { hidden: doc.hidden, addEventListener() {}, removeEventListener() {} };
              const q = new win.RecordingQuality({
                navigator: nav,
                document,
                onChange: (level, from, reasons) => changes.push({ level, from, reasons }),
              });
              return { q, changes, document };
            };
            resolve({ make, RecordingQuality: win.RecordingQuality });
          };
          win.document.head.appendChild(script);
        }),
    );

  const calm = { ms: 10000, presented: 300, handled: 300, backlog: 0 };
  const missing = { ms: 10000, presented: 300, handled: 100, backlog: 0 };

  it("starts one level down on a small computer, at normal otherwise", () => {
    load().then(({ make }) => {
      expect(make().q.current()).to.include({ name: "normal", width: 480, fps: 10, bitsPerSecond: 100000 });
      expect(make({ hardwareConcurrency: 2 }).q.current().name).to.eq("reduced");
      expect(make({ hardwareConcurrency: 8, deviceMemory: 2 }).q.current().name).to.eq("reduced");
      expect(make({ hardwareConcurrency: 2 }).q.startReasons()).to.deep.eq(["small"]);
      // A browser that says nothing of the computer starts at normal.
      expect(make({}).q.current().name).to.eq("normal");
    });
  });

  it("steps down after two strained chunks in a row, not one", () => {
    load().then(({ make }) => {
      const { q, changes } = make();
      expect(q.review(missing).name).to.eq("normal");
      expect(q.review(calm).name).to.eq("normal");
      expect(q.review(missing).name).to.eq("normal");
      expect(q.review(missing)).to.include({ name: "reduced", width: 360, fps: 6, bitsPerSecond: 60000 });
      expect(changes).to.deep.eq([{ level: 1, from: 0, reasons: ["frames"] }]);
    });
  });

  it("counts CPU pressure, long tasks and an upload backlog as strain, and never goes below minimal", () => {
    load().then(({ make }) => {
      const { q, changes } = make();
      q.pressure = "critical";
      q.review(calm);
      q.review(calm);
      q.pressure = "nominal";
      q.longTaskMs = 4000;
      q.review(calm);
      q.longTaskMs = 4000;
      q.review(calm);
      q.review({ ...calm, backlog: 6 });
      q.review({ ...calm, backlog: 6 });
      expect(q.current().name).to.eq("minimal");
      expect(changes.map((c) => c.reasons)).to.deep.eq([["cpu"], ["busy"]]);
    });
  });

  it("does not count missed frames or long tasks while the page is hidden", () => {
    load().then(({ make }) => {
      const { q, document } = make();
      document.hidden = true;
      q.longTaskMs = 9000;
      q.review(missing);
      q.longTaskMs = 9000;
      q.review(missing);
      expect(q.current().name).to.eq("normal");
      // Back on screen: the chunk it came back in was partly hidden and
      // does not count; the chunks after it do.
      document.hidden = false;
      q.review(missing);
      q.review(missing);
      expect(q.current().name).to.eq("normal");
      q.review(missing);
      expect(q.current().name).to.eq("reduced");
    });
  });

  it("steps back up after five calm minutes, and waits longer each time it had to come down again", () => {
    load().then(({ make }) => {
      const { q } = make({ hardwareConcurrency: 2 });
      const calmFor = (chunks) => {
        for (let i = 0; i < chunks; i++) q.review(calm);
      };
      calmFor(29);
      expect(q.current().name).to.eq("reduced");
      calmFor(1);
      expect(q.current().name).to.eq("normal");
      // Too much again: down, and now ten minutes to come back up.
      q.review(missing);
      q.review(missing);
      expect(q.current().name).to.eq("reduced");
      calmFor(30);
      expect(q.current().name).to.eq("reduced");
      calmFor(30);
      expect(q.current().name).to.eq("normal");
    });
  });

  it("writes the proctor's note", () => {
    load().then(({ RecordingQuality }) => {
      expect(RecordingQuality.describe(1, 0, ["cpu", "frames"])).to.eq(
        "Recording quality lowered to 360 pixels wide, 6 frames a second: the computer reports heavy CPU load, camera frames are being missed.",
      );
      expect(RecordingQuality.describe(1, null, ["small"])).to.eq(
        "Recording quality lowered to 360 pixels wide, 6 frames a second: the computer is small.",
      );
      expect(RecordingQuality.describe(0, 1, [])).to.eq("Recording quality raised to 480 pixels wide, 10 frames a second.");
    });
  });
});
