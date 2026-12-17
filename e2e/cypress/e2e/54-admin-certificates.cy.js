// Admin > Certificates: templates (create, preview, save, delete), sending
// certificates for a completed schedule, the issued list, resending, the
// certificate page and the verification log.
import { uid } from "../support/commands";
import { person, people, choiceExam, sitExam } from "../support/ops";

const DEFAULT_TEMPLATE = "Default Certificate";

// A small template that uses the candidate's name, the exam and the id.
const templateHTML = (mark) =>
  `<html><body><h1>${mark}</h1><p>{{ .StudentName }} passed {{ .ExamTitle }} with {{ .Score }}%</p><small>{{ .CertificateID }}</small></body></html>`;

// certified seeds a template, an exam that certifies with it (valid two
// years), and a completed schedule where a passed (2/2) and b failed (0/2).
// Leaves the admin signed in.
function certified() {
  const s = { template: uid("Template"), mark: uid("Certificate of merit") };
  cy.loginAdmin();
  cy.api("admin.save_certificate_template", { name: s.template, html_template: templateHTML(s.mark) });
  return choiceExam(2, { enable_certification: 1, certificate_template: s.template, expiry: 2 })
    .then((made) => {
      s.exam = made.exam;
      return cy.seedSchedule(made.exam.name);
    })
    .then((schedule) => {
      s.schedule = schedule.name;
      return people("cand", 2);
    })
    .then((cands) => {
      [s.a, s.b] = cands;
      cy.addCandidates(s.schedule, cands.map((c) => c.email));
      sitExam(s.schedule, s.a.email, () => "1").then((id) => (s.a.submission = id));
      sitExam(s.schedule, s.b.email, () => "2").then((id) => (s.b.submission = id));
      cy.shiftSchedule(s.schedule, -180);
      cy.loginAdmin();
    })
    .then(() => s);
}

// issued is `certified` with the certificate already sent; s.cert is a's.
function issued() {
  return certified().then((s) =>
    cy
      .api("admin.send_certificates", { schedule: s.schedule })
      .then((res) => {
        expect(res).to.deep.equal({ issued: 1, emailed: 1 });
        return cy.sql("SELECT id FROM certificates WHERE submission_id = $1", [s.a.submission]);
      })
      .then((rows) => {
        s.cert = rows[0].id;
        return s;
      })
  );
}

const view = (name) => cy.contains('[role="group"][aria-label="View"] button', name);
// The three lists of the section, and the dialogs their rows open: the
// template editor, and the facts of an issued certificate.
const templates = () => cy.get('[data-table="certTemplates"]');
const editor = () => cy.get("#adminCertTemplateModal[open]");
const closeEditor = () => editor().find(".dlg-foot").contains("button", "Close").click();
const issuedPanel = () => cy.get('[data-table="certificates"]');
const logPanel = () => cy.get('[data-table="verifications"]');
const facts = () => cy.get("#adminInfoModal[open]");
const board = () => cy.get("#adminScheduleModal[open]");

// templateRow finds a template in its list, which is paged, by searching.
function templateRow(name) {
  templates()
    .find('input[aria-label="Search certificate templates"]')
    .then(($in) => {
      if ($in.val() !== name) cy.wrap($in).clear({ force: true }).type(name, { force: true });
    });
  return templates().contains("tbody tr", name);
}
// Template text is full of braces, which cy.type would read as key names.
const typeTemplate = (text) => editor().find("#cert-tpl-html").clear().type(text, { parseSpecialCharSequences: false, delay: 0 });

describe("admin certificates: templates", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("has the default template and previews it in a frame that can run nothing", () => {
    cy.visit("/admin/certificates");
    cy.contains("h1", "Certificates");
    view("Issued").should("have.attr", "aria-pressed", "true");
    view("Templates").click();

    cy.get("#adminCertTemplateModal").should("not.have.attr", "open");
    templateRow(DEFAULT_TEMPLATE).click();
    editor().contains("h3", DEFAULT_TEMPLATE);
    editor().find("#cert-tpl-html").invoke("val").should("include", "{{ .StudentName }}").and("include", "{{ .CertificateID }}");
    // The name of a saved template is not editable.
    editor().find("#cert-tpl-name").should("not.be.visible");
    editor().find("iframe.preview").should("not.be.visible");

    editor().contains("button", "Preview").click();
    editor()
      .find("iframe.preview")
      .should("be.visible")
      .and("have.attr", "sandbox", "")
      .invoke("attr", "srcdoc")
      .should("include", "Asha Example")
      .and("include", "Sample Examination")
      .and("include", "CERT-SAMPLE0000")
      .and("not.include", "{{");
  });

  it("creates a template, changes it and deletes it", () => {
    const name = uid("Template");
    cy.visit("/admin/certificates");
    view("Templates").click();
    cy.contains("section.view:visible button", "+ New template").click();
    editor().contains("h3", "New certificate template");
    editor().find("#cert-tpl-name").should("be.visible").type(name);
    editor().contains("button", "Delete").should("not.be.visible");

    // A template that names a value that does not exist is refused, by
    // the preview and by the save.
    typeTemplate("<p>{{ .Nonsense }}</p>");
    editor().contains("button", "Preview").click();
    cy.uiDialog().should("contain", "Template error");
    cy.uiDialog().find("button").first().click();
    editor().contains("button", "Save template").click();
    cy.uiDialog().should("contain", "Template error");
    cy.uiDialog().find("button").first().click();
    cy.sql("SELECT id FROM certificate_templates WHERE id = $1", [name]).should("have.length", 0);

    // A sound one previews with the sample candidate. A script in it is
    // kept as text of the frame, which is sandboxed and cannot run it.
    typeTemplate(`${templateHTML("First draft")}<script>parent.document.title = "pwned"</script>`);
    editor().contains("button", "Preview").click();
    editor()
      .find("iframe.preview")
      .should("be.visible")
      .and("have.attr", "sandbox", "")
      .invoke("attr", "srcdoc")
      .should("include", "<h1>First draft</h1>")
      .and("include", "Asha Example passed Sample Examination with 85%");
    cy.title().should("not.eq", "pwned");

    editor().contains("button", "Save template").click();
    cy.toast("Template saved");
    // The saved template stays open, under its name, and is in the list.
    editor().contains("h3", name);
    editor().find("#cert-tpl-name").should("not.be.visible");
    templateRow(name).should("contain", "0 exams");
    cy.sql("SELECT html_template FROM certificate_templates WHERE id = $1", [name]).its("0.html_template").should("include", "First draft");

    // Change it: pick another template, come back, edit, save.
    closeEditor();
    templateRow(DEFAULT_TEMPLATE).click();
    editor().find("#cert-tpl-html").invoke("val").should("not.include", "First draft");
    closeEditor();
    templateRow(name).click();
    editor().find("#cert-tpl-html").invoke("val").should("include", "First draft");
    typeTemplate(templateHTML("Second draft"));
    editor().contains("button", "Save template").click();
    cy.toast("Template saved");
    cy.sql("SELECT html_template FROM certificate_templates WHERE id = $1", [name]).should("deep.equal", [
      { html_template: templateHTML("Second draft") },
    ]);

    // Delete it, after a confirmation.
    editor().contains("button", "Delete").click();
    cy.uiDialog().should("contain", "Delete this certificate template?");
    cy.confirmDialog("No");
    editor().contains("h3", name);
    editor().contains("button", "Delete").click();
    cy.confirmDialog("Yes");
    // The dialog closes with the template gone from the list.
    cy.get("#adminCertTemplateModal").should("not.have.attr", "open");
    templates().contains("td.empty-row", "No templates yet.");
    cy.sql("SELECT id FROM certificate_templates WHERE id = $1", [name]).should("have.length", 0);
  });

  it("refuses a template without a name or without a page, and keeps one an exam uses", () => {
    const name = uid("Template");
    cy.api("admin.save_certificate_template", { name, html_template: templateHTML("In use") });
    cy.seedExam({ enable_certification: 1, certificate_template: name });

    cy.visit("/admin/certificates");
    view("Templates").click();
    templateRow(name).should("contain", "1 exam").click();
    editor().contains("button", "Delete").click();
    cy.confirmDialog("Yes");
    cy.uiDialog().should("contain", "An exam still uses this template");
    cy.uiDialog().find("button").first().click();
    cy.sql("SELECT id FROM certificate_templates WHERE id = $1", [name]).should("have.length", 1);
    // Used or not is something the list filters by.
    closeEditor();
    templates().find('select[aria-label="Filter by use"]').select("Not used");
    templates().contains("td.empty-row", "No templates yet.");
    templates().find('select[aria-label="Filter by use"]').select("Used by an exam");
    templateRow(name).should("be.visible");

    cy.contains("section.view:visible button", "+ New template").click();
    typeTemplate(templateHTML("No name"));
    editor().contains("button", "Save template").click();
    cy.uiDialog().should("contain", "Give the template a plain name");
    cy.uiDialog().find("button").first().click();

    editor().find("#cert-tpl-name").type(uid("Empty"));
    editor().find("#cert-tpl-html").clear();
    editor().contains("button", "Save template").click();
    cy.uiDialog().should("contain", "The template is empty");
  });
});

describe("admin certificates: issuing", () => {
  it("sends certificates to those who passed a completed schedule and lists them", () => {
    certified().then((s) => {
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      board().contains("h3", s.schedule);
      board().contains(".dlg-body > div > .actions .badge", "Completed");
      board().contains("button", "Send certificates").should("be.visible").click();
      cy.toast("1 certificate(s) issued and emailed");

      // One certificate, for the candidate who passed, valid two years.
      cy.sql(
        `SELECT c.id, u.email, c.candidate_name, c.certificate_template_id AS template,
                (c.expiry_date - c.issue_date) AS days, c.email_sent_at IS NOT NULL AS emailed
         FROM certificates c JOIN users u ON u.id = c.candidate_id WHERE c.schedule_id = $1`,
        [s.schedule]
      ).then((rows) => {
        expect(rows).to.have.length(1);
        expect(rows[0].id).to.match(/^CERT-[A-Z2-9]{12}$/);
        expect(rows[0]).to.include({ email: s.a.email, candidate_name: s.a.name, template: s.template, emailed: true });
        expect(rows[0].days).to.be.within(730, 731);
        s.cert = rows[0].id;
      });

      // Sending again finds nobody new.
      board().contains("button", "Send certificates").click();
      cy.toast("Nobody new to certify");
      cy.sql("SELECT COUNT(*)::int AS n FROM certificates WHERE schedule_id = $1", [s.schedule]).its("0.n").should("eq", 1);

      // The candidate got one email with the link to the certificate; the
      // one who failed got none.
      cy.then(() => {
        cy.mail(s.a.email).then((mails) => {
          expect(mails).to.have.length(1);
          expect(mails[0].body).to.include(s.exam.title);
          expect(mails[0].links.some((l) => l.endsWith(`/certificate/${s.cert}`))).to.eq(true);
        });
        cy.mail(s.b.email).should("have.length", 0);

        // The issued list: found by candidate, by exam and by id.
        board().find(".dlg-foot").contains("button", "Close").click();
        cy.section("admin", "certificates");
        cy.location("pathname").should("eq", "/admin/certificates");
        const search = (text) => issuedPanel().find('input[aria-label="Search certificates"]').clear().type(text);
        search(s.a.email);
        issuedPanel().find("tbody tr").should("have.length", 1).within(() => {
          cy.contains("td.mono", s.cert);
          cy.contains("td", s.a.name);
          cy.contains("td", s.exam.title);
          cy.get("td").eq(3).invoke("text").should("match", /^\d{4}-\d\d-\d\d$/);
          cy.get("td").eq(4).invoke("text").should("match", /^\d{4}-\d\d-\d\d$/);
          cy.get("td").eq(5).should("not.have.text", "No");
        });
        // The row opens the certificate's facts, with a link to its page.
        issuedPanel().contains("tbody tr", s.cert).click();
        facts().within(() => {
          cy.contains("h3", "Certificate");
          cy.contains("dd.mono", s.cert);
          cy.contains("dd", s.a.email);
          cy.contains("dd", s.schedule);
          cy.contains("dd", s.template);
          cy.contains("a", "View").should("have.attr", "href", `/certificate/${s.cert}`).and("have.attr", "target", "_blank");
          cy.contains(".dlg-foot button", "Close").click();
        });
        search(s.exam.title);
        issuedPanel().find("tbody tr").should("have.length", 1).and("contain", s.cert);
        search(s.cert.toLowerCase());
        issuedPanel().find("tbody tr").should("have.length", 1).and("contain", s.a.email);
        search(s.b.email);
        issuedPanel().find("tbody tr").should("have.length", 1).and("contain", "No certificates yet.");
      });
    });
  });

  it("shows the certificate page to its holder and to staff, locked down, and to nobody else", () => {
    issued().then((s) => {
      // The page is the exam's template filled in with the candidate's result.
      const check = (res) => {
        expect(res.status).to.eq(200);
        expect(res.body).to.include(`<h1>${s.mark}</h1>`);
        expect(res.body).to.include(`${s.a.name} passed ${s.exam.title} with 100%`);
        expect(res.body).to.include(`<small>${s.cert}</small>`);
        // No script runs on a certificate, whatever the template says.
        expect(res.headers["content-security-policy"]).to.include("default-src 'none'").and.to.include("sandbox");
      };
      cy.request(`/certificate/${s.cert}`).then(check);
      cy.login(s.a.email);
      cy.request(`/certificate/${s.cert}`).then(check);

      // The candidate's result page links to it.
      cy.visit(`/exam/${s.a.submission}`);
      cy.get(`a[href="/certificate/${s.cert}"]`).should("be.visible");

      // Another candidate cannot tell it exists.
      cy.login(s.b.email);
      cy.request({ url: `/certificate/${s.cert}`, failOnStatusCode: false }).its("status").should("eq", 404);
    });
  });

  it("resends a certificate by email", () => {
    issued().then((s) => {
      cy.mail(s.a.email).should("have.length", 1);
      cy.visit("/admin/certificates");
      issuedPanel().find('input[aria-label="Search certificates"]').type(s.cert);
      issuedPanel().find("tbody tr").should("have.length", 1).and("contain", s.cert).click();
      facts().contains("button", "Resend").click();
      cy.toast(`Certificate emailed to ${s.a.email}`);
      cy.get("#adminInfoModal").should("not.have.attr", "open");

      cy.mail(s.a.email).then((mails) => {
        expect(mails).to.have.length(2);
        mails.forEach((m) => expect(m.links.some((l) => l.endsWith(`/certificate/${s.cert}`))).to.eq(true));
      });
      // Still one certificate: a resend issues nothing new.
      cy.sql("SELECT COUNT(*)::int AS n FROM certificates WHERE schedule_id = $1", [s.schedule]).its("0.n").should("eq", 1);
    });
  });

  it("will not certify an exam that gives no certificates", () => {
    cy.loginAdmin();
    choiceExam(1).then(({ exam }) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.visit(`/admin/schedules/${encodeURIComponent(schedule.name)}`);
        board().contains("h3", schedule.name);
        board().contains("button", "Send certificates").should("not.be.visible");
        cy.api("admin.send_certificates", { schedule: schedule.name }, { raw: true }).then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.include("This exam does not issue certificates");
        });
      });
    });
  });
});

describe("admin certificates: verification", () => {
  it("asks a visitor to sign in before verifying", () => {
    cy.logout();
    cy.visit("/verify-certificate");
    cy.contains("h3", "Certificate Verification");
    cy.contains("a", "Log in to Verify").should("have.attr", "href", "/login?redirect-to=/verify-certificate");
    cy.get("#verify-form").should("not.exist");
  });

  it("verifies a certificate and logs every check", () => {
    issued().then((s) => {
      const bogus = `CERT-${uid("X").toUpperCase().replace(/[^A-Z0-9]/g, "")}`;
      person("verifier").then((v) => {
        cy.login(v.email);

        // A real id, typed in lower case with spaces around it.
        cy.visit("/verify-certificate");
        cy.contains(".result-card-title", "Verify Certificate");
        cy.get("#cert-id-input").type(`  ${s.cert.toLowerCase()} `);
        cy.get("#verify-btn").click();
        cy.get("#verify-result").within(() => {
          cy.contains(".status-pill.status-passed", "Valid Certificate");
          cy.contains(".meta-row", "Certificate ID").should("contain", s.cert);
          cy.contains(".meta-row", "Candidate").should("contain", s.a.name);
          cy.contains(".meta-row", "Exam").should("contain", s.exam.title);
          cy.contains(".meta-row", "Issue Date").find(".meta-value").invoke("text").should("match", /^\d\d \w{3} \d{4}$/);
          cy.contains(".meta-row", "Expiry Date").find(".meta-value").invoke("text").invoke("trim").should("match", /^\d\d \w{3} \d{4}$/);
        });

        // An id nobody issued.
        cy.get("#cert-id-input").clear().type(bogus);
        cy.get("#verify-btn").click();
        cy.contains("#verify-result .text-danger", "No certificate found with this ID.");
        cy.get("#verify-result .status-pill").should("not.exist");

        // A link with the id in it verifies on arrival; a lapsed
        // certificate is reported as expired.
        cy.sql("UPDATE certificates SET expiry_date = CURRENT_DATE - 2 WHERE id = $1 RETURNING id", [s.cert]);
        cy.visit(`/verify-certificate?id=${s.cert}`);
        cy.get("#cert-id-input").should("have.value", s.cert);
        cy.contains("#verify-result .status-pill.status-failed", "Expired");
        cy.contains("#verify-result .meta-row", "Candidate").should("contain", s.a.name);

        // The admin's log has all three, newest first, with who asked.
        cy.loginAdmin();
        cy.visit("/admin/certificates");
        logPanel().should("not.be.visible");
        view("Verification log").click();
        logPanel().should("be.visible");
        // The log is searched by who checked, and filtered by the result.
        logPanel().find('input[aria-label="Search verifications"]').type(v.email);
        logPanel().find('select[aria-label="Filter by result"]').select("Not Found");
        logPanel().find("tbody tr").should("have.length", 1).and("contain", bogus);
        logPanel().find('select[aria-label="Filter by result"]').select("All results");
        logPanel()
          .find("tbody tr.row-link")
          .should("have.length", 3)
          .then(($rows) => {
            const cells = (i) => [...$rows[i].querySelectorAll("td")].map((td) => td.textContent.trim());
            expect(cells(0).slice(1, 6)).to.deep.equal([s.cert, "Expired", s.a.name, s.exam.title, v.email]);
            expect(cells(1).slice(1, 6)).to.deep.equal([bogus, "Not Found", "", "", v.email]);
            expect(cells(2).slice(1, 6)).to.deep.equal([s.cert, "Valid", s.a.name, s.exam.title, v.email]);
            expect(cells(0)[6], "the verifier's address").to.match(/^[0-9a-f.:]+$/);
          });
      });
    });
  });
});
