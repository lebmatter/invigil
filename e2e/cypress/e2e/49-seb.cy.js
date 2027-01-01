// Exams taken in Safe Exam Browser: the setting and its badges in the
// studio and admin, the candidate's way into SEB (the explainer dialog with
// the download for their device), and the exam page inside SEB, which the
// test stands in for with SEB's JavaScript API.
import { seedSitting } from "../support/exam";

const UA = {
  windows: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36",
  linux: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36",
};

// visitAs opens a page with the browser claiming to run on a platform.
function visitAs(path, platform) {
  cy.visit(path, {
    onBeforeLoad(win) {
      Object.defineProperty(win.navigator, "userAgent", { value: UA[platform] });
      Object.defineProperty(win.navigator, "platform", { value: platform === "windows" ? "Win32" : "Linux x86_64" });
      Object.defineProperty(win.navigator, "userAgentData", { value: undefined });
    },
  });
}

async function sha256(text) {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(buf), (b) => b.toString(16).padStart(2, "0")).join("");
}

// launchPath asks for a launch as the signed-in candidate and yields the
// path of its config file.
function launchPath(sub) {
  return cy.api("seb.launch", { exam_submission: sub }).then((m) => {
    expect(m.url).to.match(/^sebs?:\/\//);
    return m.url.replace(/^sebs?:\/\/[^/]+/, "");
  });
}

describe("Safe Exam Browser", () => {
  it("is a setting of the exam, marked in the studio and admin lists", () => {
    seedSitting(["choice"], { require_seb: 1, enable_screen_recording: 1 }).then(({ exam }) => {
      cy.sql("SELECT require_seb, enable_screen_recording FROM exams WHERE id = $1", [exam.name]).then((rows) => {
        expect(rows[0].require_seb).to.eq(true);
        expect(rows[0].enable_screen_recording, "SEB turns screen recording off").to.eq(false);
      });
      cy.loginAdmin();
      cy.visit("/studio/exams");
      // Searched for: the list shows the latest 10 exams, and other specs add more.
      cy.get('input[placeholder="Search exams"]').type(exam.title);
      cy.contains(".item", exam.title).find(".badge", { timeout: 10000 }).should("contain", "SEB");
      cy.visit("/admin/exams");
      cy.dtFilter('[data-table="exams"]', "seb", "Safe Exam Browser only");
      cy.contains("tr", exam.title).should("contain", "SEB");
    });
  });

  it("offers the candidate SEB with the download for their device", () => {
    seedSitting(["choice"], { require_seb: 1 }).then(({ sub }) => {
      cy.visit("/my-exams");
      cy.contains("a", "Start Exam in Safe Exam Browser").should("have.attr", "href", "/exam");

      visitAs("/exam", "windows");
      cy.get("#quiz-form").should("not.exist");
      cy.get("#seb-start").should("contain", "Start exam in Safe Exam Browser").click();
      cy.get("dialog[open]").within(() => {
        cy.contains("Install Safe Exam Browser for Windows.");
        cy.get("#seb-download").should("have.attr", "href").and("contain", "safeexambrowser.org");
        cy.get("#seb-open").should("not.be.disabled");
        cy.contains("summary", "Downloads for other devices").click();
        cy.contains("a", "Get it on the App Store").should("have.attr", "href").and("contain", "apps.apple.com");
      });

      visitAs("/exam", "linux");
      cy.get("#seb-start").click();
      cy.get("dialog[open]").within(() => {
        cy.contains("Safe Exam Browser does not run on Linux.");
        cy.get("#seb-open").should("be.disabled");
      });

      // The exam itself stays shut in this browser.
      cy.api("submission.start_exam", { exam_submission: sub }, { raw: true }).its("status").should("eq", 403);
    });
  });

  it("runs the exam in SEB once SEB proves itself", () => {
    seedSitting(["choice"], { require_seb: 1 }).then(({ sub }) => {
      launchPath(sub).then((path) => {
        cy.request(path).then((res) => {
          expect(res.headers["content-type"]).to.eq("application/seb");
          expect(res.body).to.contain("<key>startURL</key>");
        });
        const start = path.replace(/\/config\.seb$/, "/start");
        cy.sql("SELECT config_key FROM seb_launches WHERE submission_id = $1 ORDER BY created_at DESC LIMIT 1", [sub]).then(
          (rows) => {
            const key = rows[0].config_key;
            // A signed-in browser is refused the link: it is not SEB, which
            // starts with no cookies, and the link is left unused.
            cy.request({ url: start, failOnStatusCode: false }).its("status").should("eq", 403);
            cy.clearCookies();
            // Opened without SEB's API, the page cannot prove itself.
            cy.visit(start);
            cy.location("pathname").should("eq", "/exam");
            cy.contains("Safe Exam Browser could not be verified");
            cy.contains("a", "Quit Safe Exam Browser").should("have.attr", "href", "/seb/quit");

            // With SEB's JavaScript API giving the right hash, the exam opens.
            const page = Cypress.config("baseUrl").replace(/\/$/, "") + "/exam";
            cy.wrap(sha256(page + key)).then((hash) => {
              cy.visit("/exam", {
                onBeforeLoad(win) {
                  win.SafeExamBrowser = { security: { configKey: hash } };
                },
              });
            });
            cy.get("#quiz-btn", { timeout: 10000 }).should("be.visible").click();
            cy.get("#fullscreenOverlay").should("not.be.visible");
            cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Started");
          }
        );
      });
    });
  });
});
