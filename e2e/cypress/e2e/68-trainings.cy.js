// Trainings: the studio's Trainings tab (creating a training, its slides and
// mini quizzes, preview, publishing), and the learner's side.
import { uid } from "../support/commands";
import { newStaff, panel } from "../support/questions";
import { newCandidate } from "../support/exam";

function openTrainings() {
  cy.visit("/studio/trainings");
  cy.contains("section.view:visible .page-head h2", "Trainings");
}

// trainingItem is the list's item of exactly that title (not one that
// starts with it, such as its copy).
function trainingItem(title) {
  const exact = new RegExp("^" + title.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
  return panel("Trainings").contains(".item .item-title", exact).closest(".item");
}

function settings() {
  return cy.get("#trSettings[open]");
}

describe("Trainings in the studio", () => {
  let mgr;
  before(() => {
    newStaff("trmgr").then((e) => (mgr = e));
  });
  beforeEach(() => {
    cy.login(mgr);
  });

  it("creates a training with a text slide and a quiz, previews and publishes it", () => {
    const title = uid("Security basics");
    openTrainings();
    cy.contains("button", "+ New training").click();
    settings().find("#tr-title").type(title);
    settings().find("#tr-minutes").clear().type("15");
    cy.intercept("POST", "/api/trainingstudio/save_training").as("save");
    settings().contains("button", "Create training").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    trainingItem(title).should("have.class", "active").and("contain", "Draft");

    // A text slide with a two-question quiz.
    panel("Slides").contains("button", "+ Add").click();
    panel("Slides").find('.tr-add button[data-kind="Text"]').click();
    cy.get("#tr-slide-title").type("Passwords");
    cy.get('[x-ref="slideBody"]').type("Use a password manager.");
    cy.contains("button", "+ Question").click();
    cy.get("[data-quiz-question]").eq(0).within(() => {
      cy.get('textarea[aria-label="Question 1"]').type("Where do passwords go?");
      cy.get('input[aria-label="Option 1"]').type("A sticky note");
      cy.get('input[aria-label="Option 2"]').type("A password manager");
      cy.get('input[type="radio"]').eq(1).check();
      cy.get('input[aria-label="Explanation"]').type("Managers keep them safe.");
    });

    // A video slide, shown in the preview.
    panel("Slides").contains("button", "+ Add").click();
    panel("Slides").find('.tr-add button[data-kind="YouTube"]').click();
    cy.get("#tr-slide-yt").type("https://youtu.be/dQw4w9WgXcQ");
    cy.contains("button", "Preview").click();
    cy.get('.tr-video iframe[src*="youtube-nocookie.com/embed/dQw4w9WgXcQ"]').should("exist");
    cy.contains(".seg button", "Edit").click();

    panel("Slides").contains("Unsaved changes");
    panel("Slides").contains("button", "Save").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    cy.toast("Training saved");
    panel("Slides").find("[data-slide]").should("have.length", 2);

    // Saved: it comes back after a reload.
    openTrainings();
    trainingItem(title).find(".item-main").click();
    panel("Slides").find("[data-slide]").first().should("contain", "Passwords").and("contain", "1 question");
    cy.get('[x-ref="slideBody"]').should("contain", "Use a password manager.");
    cy.get("[data-quiz-question]").eq(0).find('input[type="radio"]').eq(1).should("be.checked");

    // Publish from the menu.
    trainingItem(title).find('button[aria-label="Training actions"]').click();
    trainingItem(title).find(".menu").contains("button", "Publish").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    trainingItem(title).should("contain", "Published");
  });

  it("makes a PDF slide of the pages of an uploaded PDF", () => {
    const title = uid("Handbook");
    cy.api("trainingstudio.save_training", { data: { title } });
    openTrainings();
    trainingItem(title).find(".item-main").click();
    panel("Slides").contains("button", "+ Add").click();
    panel("Slides").find('.tr-add button[data-kind="PDF"]').click();
    panel("Slides").find("[data-slide]").first().should("contain", "No PDF");
    cy.intercept("POST", "/api/trainingstudio/upload_pdf").as("upload");
    cy.get('input[type="file"][accept="application/pdf"]').selectFile("cypress/fixtures/training-deck.pdf", { force: true });
    cy.wait("@upload").its("response.statusCode").should("eq", 200);
    cy.contains("3 pages");
    cy.contains(".seg button", "Preview").click();
    cy.get(".tr-pages img").should("have.length", 3).first().should(($img) => {
      expect($img[0].naturalWidth, "page drawn").to.eq(1400);
    });
    cy.intercept("POST", "/api/trainingstudio/save_training").as("save");
    panel("Slides").contains("button", "Save").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    panel("Slides").find("[data-slide]").first().should("not.contain", "No PDF");
  });

  it("refuses to publish a training whose slide is incomplete", () => {
    const title = uid("Half done");
    cy.api("trainingstudio.save_training", { data: { title, slides: [{ kind: "YouTube" }] } });
    openTrainings();
    trainingItem(title).find(".item-main").click();
    panel("Slides").find("[data-slide]").first().should("contain", "No video");
    trainingItem(title).find('button[aria-label="Training actions"]').click();
    trainingItem(title).find(".menu").contains("button", "Publish").click();
    cy.contains("dialog", "Slide 1 has no video");
  });
});

describe("Taking a training", () => {
  let mgr, cand, title, uuid;
  before(() => {
    newStaff("trlead").then((e) => (mgr = e));
    cy.then(() => {
      cand = newCandidate("Lee", "Learner");
      title = uid("Clean desk");
      cy.login(mgr);
      cy.api("trainingstudio.save_training", {
        data: {
          title,
          status: "Published",
          enable_certificate: true,
          valid_for_days: 365,
          slides: [
            {
              kind: "Text", title: "Why", body: "<p>Lock your screen.</p>",
              quiz: [{ question: "When do you lock it?", option_1: "Never", option_2: "Whenever I leave", is_correct_2: true, explanation: "Always lock." }],
            },
            { kind: "Acknowledge", title: "Policy", body: "<p>I will keep a clean desk.</p>" },
          ],
        },
      }).then((m) => (uuid = m.short_uuid));
    });
  });

  it("is assigned from the studio, taken by the learner and completed", () => {
    // Assign from the studio's menu.
    cy.login(mgr);
    openTrainings();
    trainingItem(title).find(".item-main").click();
    trainingItem(title).find('button[aria-label="Training actions"]').click();
    trainingItem(title).find(".menu").contains("button", "Assign…").click();
    cy.get("#trAssign[open] #tr-assign-emails").type(`${cand}, nobody-${Date.now()}@example.com`);
    cy.intercept("POST", "/api/trainingstudio/assign").as("assign");
    cy.get("#trAssign[open]").contains("button", /^Assign$/).click();
    cy.wait("@assign").its("response.statusCode").should("eq", 200);
    cy.contains("dialog[open]", "No account has these emails").find('button[aria-label="Close"]').click();
    cy.get("#trAssign[open] [data-assignment]").should("have.length", 1).and("contain", cand);

    // The learner finds it in My trainings.
    cy.login(cand);
    cy.visit("/my-trainings");
    cy.get(`[data-training="${uuid}"]`).should("contain", "Not started").contains("a", "Start").click();
    cy.location("pathname").should("eq", `/training/${uuid}`);
    cy.contains("h1", title);

    // In order: the statement waits for the quiz.
    cy.get("[data-tp-slide]").eq(1).should("be.disabled");
    cy.get("[data-tp-next]").should("be.disabled");
    cy.contains(".tp-needs", "Answer correctly: 1 question");

    // A wrong answer says try again, without the right one.
    cy.intercept("POST", "/api/training/record").as("record");
    cy.get("[data-tp-question]").within(() => {
      cy.contains("label", "Never").click();
      cy.contains("button", "Check answer").click();
    });
    cy.wait("@record");
    cy.get("[data-tp-question] .tp-verdict:visible").should("have.length", 1).and("contain", "Try again");
    cy.get("[data-tp-question] .tp-expl").should("not.be.visible");
    cy.get("[data-tp-question]").within(() => {
      cy.contains("label", "Whenever I leave").click();
      cy.contains("button", "Check answer").click();
    });
    cy.get("[data-tp-question] .tp-verdict:visible").should("have.length", 1).and("contain", "Correct");
    cy.get("[data-tp-question] .tp-expl").should("be.visible").and("contain", "Always lock.");
    cy.get("[data-tp-slide]").eq(0).should("have.class", "done");

    // The statement: acknowledged, and the training is done.
    cy.get("[data-tp-next]").should("not.be.disabled").click();
    cy.contains(".tp-slide h2", "Policy");
    cy.get("[data-tp-ack]").check();
    cy.get(".tp-done").should("be.visible").and("contain", "You completed this training").and("contain", "It counts until");
    cy.contains(".tp-progress", "2 of 2");
    cy.get('.tp-done a[href^="/certificate/CERT-"]').should("be.visible");

    // Back in the list, and reopened on the last slide.
    cy.visit("/my-trainings");
    cy.get(`[data-training="${uuid}"]`).should("contain", "Completed").and("contain", "Review").and("contain", "Valid until");
    cy.get(`[data-training="${uuid}"] a[href^="/certificate/CERT-"]`).should("contain", "Certificate");
    cy.visit(`/training/${uuid}`);
    cy.contains(".tp-slide h2", "Policy");
    cy.get("[data-tp-ack]").should("be.checked").and("be.disabled");
  });

  it("shows the learners' progress to staff, with a CSV", () => {
    cy.login(mgr);
    openTrainings();
    trainingItem(title).find(".item-main").click();
    trainingItem(title).find('button[aria-label="Training actions"]').click();
    trainingItem(title).find(".menu").contains("button", "Progress…").click();
    cy.get("#trProgress[open]").within(() => {
      cy.contains(".tr-counts div", "Completed").find("dd").should("have.text", "1");
      cy.contains("th", "Policy");
      cy.get("[data-learner]").should("have.length", 1).and("contain", cand).and("contain", "2/2");
      cy.get('select[aria-label="Status"]').select("Not started");
      cy.get("[data-learner]").should("have.length", 0);
      cy.contains("a", "CSV").should("have.attr", "href").then((href) => {
        cy.request(href).then((r) => {
          expect(r.headers["content-type"]).to.match(/^text\/csv/);
          expect(r.body).to.contain(cand).and.to.contain("Policy acknowledged");
        });
      });
    });
  });

  it("refuses someone it is not assigned to", () => {
    cy.loginAdmin();
    const other = newCandidate("Nia", "Nobody");
    cy.login(other);
    cy.request({ url: `/training/${uuid}`, failOnStatusCode: false }).its("status").should("eq", 403);
  });
});

// saveTraining saves a training through the API as the signed-in staff
// member and yields it.
function saveTraining(data) {
  return cy.api("trainingstudio.save_training", { data });
}

describe("More of the player", () => {
  let mgr, cand;
  before(() => {
    newStaff("trplay").then((e) => (mgr = e));
    cy.then(() => {
      cand = newCandidate("Pat", "Player");
    });
  });

  it("lets anyone signed in take a self-enrolment training, with a PDF slide and a least time", () => {
    const title = uid("Handbook tour");
    cy.login(mgr);
    saveTraining({ title }).then((t) => {
      openTrainings();
      trainingItem(title).find(".item-main").click();
      panel("Slides").contains("button", "+ Add").click();
      panel("Slides").find('.tr-add button[data-kind="PDF"]').click();
      cy.intercept("POST", "/api/trainingstudio/upload_pdf").as("upload");
      cy.get('input[type="file"][accept="application/pdf"]').selectFile("cypress/fixtures/training-deck.pdf", { force: true });
      cy.wait("@upload").its("response.statusCode").should("eq", 200);
      cy.get("#tr-slide-secs").clear().type("3");
      cy.intercept("POST", "/api/trainingstudio/save_training").as("save");
      panel("Slides").contains("button", "Save").click();
      cy.wait("@save").its("response.statusCode").should("eq", 200);

      // Self enrolment, in the settings; then publish.
      trainingItem(title).find('button[aria-label="Training actions"]').click();
      trainingItem(title).find(".menu").contains("button", "Settings").click();
      settings().find("#tr-self").check();
      settings().contains("button", "Save settings").click();
      cy.wait("@save").its("response.statusCode").should("eq", 200);
      trainingItem(title).find('button[aria-label="Training actions"]').click();
      trainingItem(title).find(".menu").contains("button", "Publish").click();
      cy.wait("@save").its("response.statusCode").should("eq", 200);

      // Not assigned, the candidate takes it from its link.
      cy.login(cand);
      cy.visit(`/training/${t.short_uuid}`);
      cy.get(".tp-page img").should("have.length", 3).first().should(($img) => {
        expect($img[0].naturalWidth, "page drawn").to.be.greaterThan(0);
      });
      // One slide: no Next.
      cy.get("[data-tp-next]").should("not.be.visible");
      // The pages come into view one by one; the time runs meanwhile.
      cy.contains(".tp-needs", /See every page \([0-2] of 3\)/, { timeout: 10000 });
      cy.get(".tp-page").each(($p) => cy.wrap($p).scrollIntoView({ duration: 200 }));
      cy.get(".tp-done", { timeout: 15000 }).should("be.visible").and("contain", "You completed this training");
      cy.visit("/my-trainings");
      cy.contains(".tile", title).should("contain", "Self enrolled").and("contain", "Completed");
    });
  });

  it("asks the learner's word when the video player says nothing", () => {
    const title = uid("Welcome video");
    // No request leaves for YouTube: the embed is an empty page here.
    cy.intercept("https://www.youtube-nocookie.com/**", { statusCode: 200, body: "<html><body></body></html>", headers: { "content-type": "text/html" } });
    cy.login(mgr);
    saveTraining({ title, status: "Published", self_enroll: true,
      slides: [{ kind: "YouTube", title: "Hello", youtube_url: "https://youtu.be/dQw4w9WgXcQ" }] }).then((t) => {
      cy.login(cand);
      cy.visit(`/training/${t.short_uuid}`);
      cy.contains(".tp-needs", "Play the video to the end");
      cy.get(".tp-self", { timeout: 25000 }).should("be.visible").and("contain", "The player is not reporting back")
        .contains("button", "I have watched the video").click();
      cy.get(".tp-done").should("be.visible").and("contain", "You completed this training");
      cy.sql(`SELECT p.video_done, p.video_self_said FROM training_slide_progress p
        JOIN training_enrolments e ON e.id = p.enrolment_id WHERE e.training_id = $1`, [t.name]).then((rows) => {
        expect(rows).to.deep.eq([{ video_done: true, video_self_said: true }]);
      });
    });
  });

  it("previews a draft for staff, every slide open and nothing kept", () => {
    const title = uid("Draft preview");
    cy.login(mgr);
    saveTraining({ title, slides: [
      { kind: "Text", title: "One", body: "<p>First</p>", quiz: [{ question: "Pick b", option_1: "a", option_2: "b", is_correct_2: true, explanation: "It is b." }] },
      { kind: "Acknowledge", title: "Two", body: "<p>I agree</p>" },
    ] }).then((t) => {
      cy.visit(`/training/${t.short_uuid}`);
      cy.contains(".tp-banner", "Preview");
      cy.get("[data-tp-slide]").eq(1).should("not.be.disabled");
      // The key is shown in a preview.
      cy.get("[data-tp-question]").should("contain", "It is b.").find(".tp-opt.key").should("contain", "b");
      cy.get("[data-tp-slide]").eq(1).click();
      cy.get("[data-tp-ack]").check();
      cy.sql("SELECT COUNT(*)::int AS n FROM training_enrolments WHERE training_id = $1", [t.name]).its("0.n").should("eq", 0);
      // A learner cannot open a draft.
      cy.login(cand);
      cy.request({ url: `/training/${t.short_uuid}`, failOnStatusCode: false }).its("status").should("eq", 404);
    });
  });
});

describe("Training records in the studio", () => {
  let mgr, cand;
  before(() => {
    newStaff("trrec").then((e) => (mgr = e));
    cy.then(() => {
      cand = newCandidate("Rae", "Record");
    });
  });

  it("duplicates, archives and deletes a training, typing its name when learners have taken it", () => {
    const title = uid("Records");
    cy.login(mgr);
    saveTraining({ title, status: "Published", self_enroll: true, enable_certificate: true,
      slides: [{ kind: "Acknowledge", title: "Policy", body: "<p>I agree</p>" }] }).then((t) => {
      // A learner completes it and earns a certificate.
      cy.login(cand);
      cy.visit(`/training/${t.short_uuid}`);
      cy.get("[data-tp-ack]").check();
      cy.get('.tp-done a[href^="/certificate/CERT-"]').invoke("attr", "href").then((href) => {
        const cert = href.split("/").pop();
        // Verification says it is a training's.
        cy.visit(`/verify-certificate?id=${cert}`);
        cy.contains(".meta-row", "Training").should("contain", title);
      });

      cy.login(mgr);
      openTrainings();
      trainingItem(title).find(".item-main").click();
      trainingItem(title).find('button[aria-label="Training actions"]').click();
      trainingItem(title).find(".menu").contains("button", "Duplicate").click();
      cy.toast("Training duplicated");
      trainingItem(`${title} (Copy)`).should("contain", "Draft");

      // Archive the copy: it leaves the studio, which has no Archived view.
      trainingItem(`${title} (Copy)`).find('button[aria-label="Training actions"]').click();
      trainingItem(`${title} (Copy)`).find(".menu").contains("button", "Archive").click();
      cy.answerArchive("Archive");
      panel("Trainings").contains(".item .item-title", `${title} (Copy)`).should("not.exist");
      panel("Trainings").find(".archived-toggle").should("not.exist");
      cy.reload();
      panel("Trainings").contains(".item .item-title", `${title}`).should("exist");
      panel("Trainings").contains(".item .item-title", `${title} (Copy)`).should("not.exist");

      // The admin's Trainings table has it, in its Archived view, and brings it back.
      cy.loginAdmin();
      cy.visit("/admin/trainings");
      const TR = '[data-table="trainings"]';
      cy.get(TR).find("input[type=search]").type(`${title} (Copy)`);
      cy.get(TR).find("tbody").should("not.contain", `${title} (Copy)`);
      cy.get(TR).find(".dt-archived").click();
      cy.get(TR).contains("tbody tr", `${title} (Copy)`).find(".dt-arch").should("have.text", "Archived");
      cy.get(TR).contains("tbody tr", `${title} (Copy)`).find('[data-a="rowmenu"]').click();
      cy.get(TR).contains('.dt-pop [role="menuitem"]', "Unarchive").click();
      cy.answerArchive("Unarchive");
      cy.toast("Unarchived training");
      cy.get(TR).find(".dt-archived").click();
      cy.get(TR).contains("tbody tr", `${title} (Copy)`).should("exist");
      cy.login(mgr);
      openTrainings();
      trainingItem(`${title} (Copy)`).should("exist");

      // Delete the original: it says whose records go, and wants the name typed.
      trainingItem(title).find(".item-main").click();
      trainingItem(title).find('button[aria-label="Training actions"]').click();
      trainingItem(title).find(".menu").contains("button", "Delete").click();
      cy.deleteDialog().should("contain", "1 learner").and("contain", "1 issued certificate");
      cy.deleteDialog().contains(".dlg-foot button", "Delete").should("be.disabled");
      cy.deleteDialog().find("#rec-del-confirm").type(t.name);
      cy.answerDelete("Delete");
      cy.sql("SELECT COUNT(*)::int AS n FROM trainings WHERE id = $1", [t.name]).its("0.n").should("eq", 0);
      cy.sql("SELECT COUNT(*)::int AS n FROM certificates WHERE training_id = $1", [t.name]).its("0.n").should("eq", 0);
    });
  });
});
