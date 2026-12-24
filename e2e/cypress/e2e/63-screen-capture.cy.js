// Screenshots of the candidate's screen (static/js/screenCapture.js): a
// large screen is scaled down to at most 1,600 pixels wide, a small one is
// kept as it is. The shared screen is a canvas of the given size, so no
// screen-picker is needed.
describe("screen capture", () => {
  // shoot captures one screenshot of a width x height screen and yields the
  // JPEG's size in pixels.
  const shoot = (width, height) =>
    cy.visit("/login").then((win) =>
      new Cypress.Promise((resolve, reject) => {
        const script = win.document.createElement("script");
        script.src = "/static/js/screenCapture.js";
        script.onerror = () => reject(new Error("screenCapture.js did not load"));
        script.onload = () => {
          const canvas = win.document.createElement("canvas");
          canvas.width = width;
          canvas.height = height;
          const ctx = canvas.getContext("2d");
          const paint = () => {
            ctx.fillStyle = "#335";
            ctx.fillRect(0, 0, width, height);
          };
          paint();
          const stream = canvas.captureStream(5);
          const timer = win.setInterval(paint, 100);

          const ScreenCapture = win.eval("ScreenCapture");
          const capture = new ScreenCapture({ examSubmission: "test" });
          capture.stream = stream;
          capture.videoTrack = stream.getVideoTracks()[0];

          win.recordingQueue = {
            add(kind, blob) {
              win.clearInterval(timer);
              capture.destroy();
              win.createImageBitmap(blob).then(
                (bmp) => resolve({ kind, type: blob.type, width: bmp.width, height: bmp.height }),
                reject,
              );
            },
          };
          // The first try opens the hidden <video>; it has no frame size
          // until it plays, so try until a screenshot is queued.
          const tryShot = () => {
            if (capture.destroyed) return;
            capture.captureScreenshot("Test event");
            win.setTimeout(tryShot, 200);
          };
          tryShot();
        };
        win.document.head.appendChild(script);
      }),
    );

  it("scales a 4K screen down to 1,600 pixels wide", () => {
    shoot(3840, 2160).should("deep.equal", { kind: "screenshot", type: "image/jpeg", width: 1600, height: 900 });
  });

  it("keeps a screen narrower than 1,600 pixels at its own size", () => {
    shoot(1280, 800).should("deep.equal", { kind: "screenshot", type: "image/jpeg", width: 1280, height: 800 });
  });
});
