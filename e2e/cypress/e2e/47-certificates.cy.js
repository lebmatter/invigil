// Certificates from the candidate's side: the link on the result page and
// My exams once one is issued, the certificate page itself, the emailed
// link, and the verification page.
import { email } from "../support/commands";
import { newCandidate, seedChoiceExam, sit, submissionId } from "../support/exam";

// issued seeds an exam that certifies, two candidates (Meera passes, Omar
// fails), completes the schedule and issues the certificates as an admin.
// Yields {exam, schedule, passed, failed, cert} where cert is the id of
// Meera's certificate.
function issued(over) {
  cy.loginAdmin();
  const passed = newCandidate("Meera", "Pillai");
  const failed = newCandidate("Omar", "Khan");
  return cy.api("admin.get_certificate_templates").then((templates) => {
    expect(templates, "certificate templates").to.have.length.greaterThan(0);
    return seedChoiceExam(
      4,
      Object.assign({ enable_certification: 1, certificate_template: templates[0].name, pass_percentage: 50 }, over || {})
    ).then((exam) =>
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [passed, failed]);
        sit(passed, schedule.name, 3);
        sit(failed, schedule.name, 1);
        cy.loginAdmin();
        cy.shiftSchedule(schedule.name, -180);
        cy.api("admin.send_certificates", { schedule: schedule.name }).should("deep.eq", { issued: 1, emailed: 1 });
        return cy
          .sql("SELECT id FROM certificates WHERE schedule_id = $1", [schedule.name])
          .then((rows) => {
            expect(rows).to.have.length(1);
            return { exam, schedule, passed, failed, cert: rows[0].id };
          });
      })
    );
  });
}

describe("certificate: for the candidate", () => {
  it("links the certificate from the result page and opens it", () => {
    issued().then(({ exam, schedule, passed, cert }) => {
      expect(cert).to.match(/^CERT-[A-Z2-9]{12}$/);
      cy.login(passed);
      submissionId(passed, schedule.name).then((sub) => {
        cy.visit("/exam/" + sub);
        cy.contains(".result-card-title", "Score Card");
        cy.contains(".result-meta .meta-row", "Certificate")
          .contains("a", "View Certificate")
          .should("have.attr", "href", "/certificate/" + cert);

        cy.contains("a", "View Certificate").click();
        cy.location("pathname").should("eq", "/certificate/" + cert);
        cy.contains("Meera Pillai");
        cy.contains(exam.title);
        cy.contains(cert);
        // The certificate is drawn as an image, and can be had as a PDF.
        cy.get(".cert-sheet img")
          .should("have.attr", "src", "/certificate/" + cert + "/image.svg")
          .and(($img) => expect($img[0].naturalWidth).to.be.greaterThan(0));
        cy.contains("a", "Download PDF").should("have.attr", "href", "/certificate/" + cert + "/certificate.pdf");
        cy.request("/certificate/" + cert + "/image.svg").then((res) => {
          expect(res.headers["content-security-policy"]).to.contain("default-src 'none'").and.to.contain("sandbox");
        });
      });
    });
  });

  it("links it from My exams and emails the link", () => {
    issued().then(({ exam, passed, cert }) => {
      cy.login(passed);
      cy.visit("/my-exams");
      cy.contains("#exams tbody tr", exam.title).within(() => {
        cy.contains(".badge", "Passed");
        cy.contains("a.button", "Certificate").should("have.attr", "href", "/certificate/" + cert).find("svg");
      });
      cy.mailLink(passed, /\/certificate\//).should("match", new RegExp("/certificate/" + cert + "$"));
    });
  });

  it("gives no certificate to a candidate who failed", () => {
    issued().then(({ exam, schedule, failed, cert }) => {
      cy.login(failed);
      submissionId(failed, schedule.name).then((sub) => {
        cy.visit("/exam/" + sub);
        cy.contains(".result-card-title", "Score Card");
        cy.contains(".result-hero .status-pill", "Failed");
        cy.contains("a", "View Certificate").should("not.exist");
        cy.visit("/my-exams");
        cy.contains("#exams tbody tr", exam.title).contains("a", "Certificate").should("not.exist");
        cy.mail(failed).then((mails) => {
          expect(mails.filter((m) => (m.links || []).some((l) => /\/certificate\//.test(l)))).to.have.length(0);
        });
        // And cannot open the other candidate's: it does not exist for them.
        cy.request({ url: "/certificate/" + cert, failOnStatusCode: false }).its("status").should("eq", 404);
      });
    });
  });

  it("marks an exam that certifies on its dashboard card", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(2, { enable_certification: 1 }).then((exam) => {
      cy.seedSchedule(exam.name, { schedule_type: "Flexible", schedule_expire_in_days: 2 }).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        cy.login(who);
        cy.visit("/my-exams");
        cy.contains("#live article.tile", exam.title).contains(".tile-tags .badge", "Certificate");
      });
    });
  });

  it("does not issue twice, and not for an exam without certification", () => {
    issued().then(({ schedule }) => {
      cy.api("admin.send_certificates", { schedule: schedule.name }).should("deep.eq", { issued: 0, emailed: 0 });
      cy.sql("SELECT count(*)::int AS n FROM certificates WHERE schedule_id = $1", [schedule.name]).its("0.n").should("eq", 1);
    });
    seedChoiceExam(2).then((exam) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.api("admin.send_certificates", { schedule: schedule.name }, { raw: true }).then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.contain("This exam does not issue certificates");
        });
      });
    });
  });
});

describe("certificate: verification", () => {
  it("asks a guest to log in first", () => {
    cy.logout();
    cy.visit("/verify-certificate");
    cy.contains("h1", "Certificate Verification");
    cy.contains("a", "Log in to Verify").should("have.attr", "href", "/login?redirect-to=/verify-certificate");
    cy.get("#verify-form").should("not.exist");
  });

  it("confirms a genuine certificate to any signed-in user", () => {
    issued({ expiry: 2 }).then(({ exam, cert }) => {
      const checker = email("checker");
      cy.ensureUser({ email: checker, first_name: "Hira", last_name: "Recruiter" });
      cy.login(checker);
      cy.visit("/verify-certificate");
      cy.contains(".result-card-title", "Verify Certificate");
      // Typed in lower case with spaces around, as people do.
      cy.get("#cert-id-input").type("  " + cert.toLowerCase() + " ");
      cy.get("#verify-btn").click();

      cy.contains("#verify-result .status-pill", "Valid Certificate").should("have.class", "status-passed");
      const row = (label) => cy.contains("#verify-result .meta-row", label).find(".meta-value");
      row("Certificate ID").should("have.text", cert);
      row("Candidate").should("have.text", "Meera Pillai");
      row("Exam").should("have.text", exam.title);
      row("Issue Date").invoke("text").should("not.eq", "—");
      // Two years of validity.
      row("Expiry Date").invoke("text").should("contain", String(new Date().getFullYear() + 2));
      cy.sql("SELECT result FROM certificate_verifications WHERE certificate_id = $1", [cert]).should("deep.eq", [{ result: "Valid" }]);
    });
  });

  it("says a certificate without an expiry never expires, and one past it has expired", () => {
    issued().then(({ cert }) => {
      cy.visit("/verify-certificate?id=" + cert);
      // The id in the link is looked up at once.
      cy.get("#cert-id-input").should("have.value", cert);
      cy.contains("#verify-result .status-pill", "Valid Certificate");
      cy.contains("#verify-result .meta-row", "Expiry Date").find(".meta-value").invoke("text").invoke("trim").should("eq", "No expiry");

      cy.sql("UPDATE certificates SET expiry_date = current_date - 10 WHERE id = $1", [cert]);
      cy.get("#verify-btn").click();
      cy.contains("#verify-result .status-pill", "Expired").should("have.class", "status-failed");
      cy.contains("#verify-result .status-pill", "Valid Certificate").should("not.exist");
    });
  });

  it("says so for an id that was never issued", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    cy.visit("/verify-certificate");
    cy.get("#cert-id-input").type("CERT-NEVERISSUED99");
    cy.get("#verify-btn").click();
    cy.contains("#verify-result", "Not Found").and("contain", "No certificate found with this ID.");
    cy.get("#verify-result .status-pill").should("not.exist");
    cy.sql("SELECT result FROM certificate_verifications WHERE certificate_id = $1 ORDER BY id DESC LIMIT 1", ["CERT-NEVERISSUED99"])
      .its("0.result")
      .should("eq", "Not Found");
    // A new lookup replaces the answer of the last one.
    cy.get("#cert-id-input").clear();
    cy.get("#verify-btn").click();
    cy.contains("#verify-result", "No certificate found with this ID.");
  });
});
