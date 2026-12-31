// Admin > Certificate templates: Typst templates (create, preview, save,
// copy, delete); Admin > Certificates: sending certificates for a completed
// schedule, the issued list, resending, the certificate page and the
// verification log.
import { uid } from "../support/commands";
import { person, people, choiceExam, sitExam } from "../support/ops";

const DEFAULT_TEMPLATE = "Default Certificate";

// A small Typst template that uses the candidate's name, the exam and the id.
const templateTypst = (mark) =>
  `#let d = json("data.json")\n= ${mark}\n#d.student_name passed #d.exam_title with #d.score%\n\n#d.certificate_id\n`;

// certified seeds a template, an exam that certifies with it (valid two
// years), and a completed schedule where a passed (2/2) and b failed (0/2).
// Leaves the admin signed in.
function certified() {
  const s = { template: uid("Template"), mark: uid("Certificate of merit") };
  cy.loginAdmin();
  cy.api("admin.save_certificate_template", { name: s.template, template: templateTypst(s.mark) });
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
// The editor's fields, on a template's page.
const SOURCE = "#cert-tpl-source-admin";
const NAME = "#cert-tpl-name-admin";
// The lists of the sections, and what their rows open: a template's page,
// an issued certificate's page, a schedule's page.
const templates = () => cy.get('[data-table="certTemplates"]');
const editor = () => cy.get("#cert-template-page");
const tab = (name) => editor().contains(".studio-tabs a", name);
const backToList = () => editor().contains(".page-head .crumb", "Certificate templates").click();
// The dialog that names a new template or a copy.
const namer = () => cy.get("#adminNewCertTplModal[open]");
const templateSource = (name) => cy.sql("SELECT source FROM certificate_templates WHERE id = $1", [name]).its("0.source");
const issuedPanel = () => cy.get('[data-table="certificates"]');
const logPanel = () => cy.get('[data-table="verifications"]');
const certPage = () => cy.get("#certificate-page");
const certTab = (name) => certPage().contains(".studio-tabs a", name);
const fact = (label) => certPage().contains(".facts dt", label).next("dd");
const board = () => cy.get("#schedule-page");

// templateRow finds a template in its list, which is paged, by searching.
function templateRow(name) {
  templates()
    .find("input[type=search]")
    .then(($in) => {
      if ($in.val() !== name) cy.wrap($in).clear({ force: true }).type(name, { force: true });
    });
  return templates().contains("tbody tr", name);
}
// Template text may hold braces, which cy.type would read as key names.
const typeTemplate = (text) => editor().find(SOURCE).clear().type(text, { parseSpecialCharSequences: false, delay: 0 });
// The preview: an image of the compiled template, or Typst's errors.
const previewImage = () => editor().find(".cert-preview img");
const diagnostics = () => editor().find(".cert-diagnostics");

describe("admin certificates: templates", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("has the stock templates and compiles one into a preview image when opened", () => {
    cy.visit("/admin/certificates");
    cy.contains("h1", "Certificates");
    view("Issued").should("have.attr", "aria-pressed", "true");
    cy.contains("section.view:visible a", "Certificate templates").click();
    cy.location("pathname").should("eq", "/admin/certificate-templates");
    cy.contains("h1", "Certificate templates");
    // The three that come with Invigil are marked as stock.
    ["Default Certificate", "Modern Landscape", "Elegant Portrait"].forEach((n) => templateRow(n).should("contain", "Stock"));

    templateRow(DEFAULT_TEMPLATE).click();
    cy.location("pathname").should("eq", `/admin/certificate-templates/${encodeURIComponent(DEFAULT_TEMPLATE)}`);
    editor().contains("h1", DEFAULT_TEMPLATE).contains(".badge", "Stock");
    editor().contains('[role="status"]', "Loading").should("not.be.visible");
    editor().find(SOURCE).invoke("val").should("include", 'json("data.json")').and("include", "d.student_name");
    // The name of a saved template is not editable.
    editor().find(NAME).should("not.be.visible");

    // Opening it compiles it: the preview is an SVG image, with no errors.
    previewImage().should("be.visible").invoke("attr", "src").should("match", /^data:image\/svg\+xml;base64,/);
    diagnostics().should("not.be.visible");

    // A stock template cannot be deleted, only copied or archived.
    editor().find(".record-more").click();
    editor().contains(".menu [role=menuitem]", "Make a copy").should("be.visible");
    editor().find(".record-more").click();
    editor().recordAction("Delete");
    cy.deleteDialog().should("contain", "come with Invigil").find(".dlg-foot").should("not.contain", "Delete");
    cy.answerDelete("Cancel");

    // Live preview compiles a moment after typing stops.
    cy.intercept("POST", "/api/admin/preview_certificate_template").as("preview");
    editor().find(SOURCE).type(" ", { delay: 0 });
    cy.wait("@preview");
    editor().contains("Changed since this preview").should("not.be.visible");
    // Without it, an edit marks the preview stale until it is compiled again.
    editor().find(".cert-live input").uncheck();
    editor().find(SOURCE).type(" ", { delay: 0 });
    editor().contains("Changed since this preview").should("be.visible");
    editor().recordAction("Preview");
    editor().contains("Changed since this preview").should("not.be.visible");
    editor().find(".cert-live input").check();
  });

  it("copies a stock template under a new name", () => {
    const name = uid("Copy");
    cy.visit("/admin/certificate-templates");
    templateRow("Elegant Portrait").click();
    editor().recordAction("Make a copy");
    namer().contains("h3", "Copy of the template");
    namer().find("#new-cert-tpl-name").should("have.value", "Elegant Portrait (copy)");
    // A new template may not take a name in use.
    namer().find("#new-cert-tpl-name").clear().type("Modern Landscape");
    namer().contains("button", "Create template").click();
    cy.uiDialog().should("contain", "There is a template named Modern Landscape already");
    cy.uiDialog().find("button").first().click();
    namer().find("#new-cert-tpl-name").clear().type(name);
    namer().contains("button", "Create template").click();
    cy.toast("Template created");
    // The copy opens as its own page.
    cy.location("pathname").should("eq", `/admin/certificate-templates/${encodeURIComponent(name)}`);
    editor().contains("h1", name).find(".badge").should("not.be.visible");
    editor().find(".record-more").click();
    editor().contains(".menu [role=menuitem]", "Delete").should("be.visible");
    editor().find(".record-more").click();
    cy.sql("SELECT source FROM certificate_templates WHERE id = $1", [name]).its("0.source").should("include", "of Excellence");
    cy.sql("DELETE FROM certificate_templates WHERE id = $1", [name]);
  });

  it("creates a template, changes it and deletes it", () => {
    const name = uid("Template");
    cy.visit("/admin/certificate-templates");
    cy.contains("section.view:visible button", "+ New template").click();
    namer().contains("h3", "New certificate template");
    namer().contains("button", "Create template").should("be.disabled");
    namer().find("#new-cert-tpl-name").type(name);
    namer().contains("button", "Create template").click();
    cy.toast("Template created");
    // A new template starts from the stock one, and opens.
    editor().contains("h1", name);
    editor().find(SOURCE).invoke("val").should("include", 'json("data.json")');
    templateSource(name).should("include", 'json("data.json")');

    // A template that reads a value that does not exist is refused: the
    // preview lists the error at its line, which a click selects, and the
    // save says so too.
    typeTemplate('#let d = json("data.json")\n#d.nonsense\n');
    editor().recordAction("Preview");
    previewImage().should("not.be.visible");
    diagnostics().should("be.visible").contains("li.error", "line 2, column").and("contain", "nonsense").click();
    editor().find(SOURCE).then(($ta) => {
      const ta = $ta[0];
      expect(ta.value.slice(ta.selectionStart, ta.selectionEnd)).to.contain("nonsense");
    });
    editor().recordSave();
    cy.uiDialog().should("contain", "The template has errors");
    cy.uiDialog().find("button").first().click();
    templateSource(name).should("not.include", "nonsense");

    // A sound one compiles; Ctrl+Enter previews. A value is inserted with
    // a click.
    typeTemplate(templateTypst("First draft"));
    editor().contains(".cert-fields button", "issue_date").click();
    editor().find(SOURCE).invoke("val").should("include", "#d.issue_date");
    editor().find(SOURCE).type("{ctrl}{enter}");
    previewImage().should("be.visible").invoke("attr", "src").should("match", /^data:image\/svg\+xml;base64,/);

    editor().recordSave();
    cy.toast("Template saved");
    templateSource(name).should("include", "First draft");
    backToList();
    templateRow(name).should("contain", "0 exams");

    // Change it: open another template, come back, edit, save.
    templateRow(DEFAULT_TEMPLATE).click();
    editor().contains("h1", DEFAULT_TEMPLATE);
    editor().find(SOURCE).invoke("val").should("not.include", "First draft");
    backToList();
    templateRow(name).click();
    editor().find(SOURCE).invoke("val").should("include", "First draft");
    typeTemplate(templateTypst("Second draft"));
    // The first save's toast may still show: wait for this save itself.
    cy.intercept("POST", "/api/admin/save_certificate_template").as("save");
    editor().recordSave();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    cy.sql("SELECT source FROM certificate_templates WHERE id = $1", [name]).should("deep.equal", [
      { source: templateTypst("Second draft").trim() },
    ]);

    // Delete it, after a confirmation.
    editor().recordAction("Delete");
    cy.deleteDialog().should("contain", "Delete this certificate template");
    cy.answerDelete("Cancel");
    editor().contains("h1", name);
    editor().recordAction("Delete");
    cy.answerDelete("Delete");
    // Back on the list, with the template gone.
    cy.location("pathname").should("eq", "/admin/certificate-templates");
    templates().contains("td.none", "No templates match.");
    cy.sql("SELECT id FROM certificate_templates WHERE id = $1", [name]).should("have.length", 0);
  });

  it("lists the exams that use a template, keeps it while they do, and refuses an empty one", () => {
    const name = uid("Template");
    cy.api("admin.save_certificate_template", { name, template: templateTypst("In use") });
    cy.seedExam({ enable_certification: 1, certificate_template: name }).then((exam) => {
      cy.visit("/admin/certificate-templates");
      templateRow(name).should("contain", "1 exam").click();
      editor().recordAction("Delete");
      cy.deleteDialog().should("contain", "1 exam uses this template").find(".dlg-foot").should("not.contain", "Delete");
      cy.answerDelete("Cancel");
      cy.sql("SELECT id FROM certificate_templates WHERE id = $1", [name]).should("have.length", 1);

      // Its Used by tab lists that exam, which a click opens.
      tab("Used by").click();
      cy.location("pathname").should("eq", `/admin/certificate-templates/${encodeURIComponent(name)}/exams`);
      cy.get('[data-table="certTplExams"] tbody tr.dt-row').should("have.length", 1).and("contain", exam.title).click();
      cy.location("pathname").should("eq", `/admin/exams/${exam.name}`);
      cy.go("back");
      tab("Used by").should("have.attr", "aria-current", "page");

      // An empty template is refused.
      tab("Template").click();
      editor().find(SOURCE).clear();
      editor().recordSave();
      cy.uiDialog().should("contain", "The template is empty");
      cy.uiDialog().find("button").first().click();

      // Used or not is something the list filters by.
      backToList();
      cy.dtFilter('[data-table="certTemplates"]', "exams", null, { op: "eq", values: ["0"] });
      templates().contains("td.none", "No templates match.");
      cy.dtFilter('[data-table="certTemplates"]', "exams", null, { op: "gte", values: ["1"] });
      templateRow(name).should("be.visible");
    });

    // A name must be plain.
    cy.api("admin.save_certificate_template", { name: "", template: templateTypst("No name"), new: true }, { raw: true })
      .its("body.message").should("contain", "Give the template a plain name");
    cy.visit(`/admin/certificate-templates/${uid("Nobody")}`);
    editor().find('[role="alert"]').should("be.visible").and("contain", "There is no certificate template called");
  });
});

describe("admin certificates: issuing", () => {
  it("sends certificates to those who passed a completed schedule and lists them", () => {
    certified().then((s) => {
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}/actions`);
      board().contains("h1", s.schedule);
      board().contains("h1 .badge", "Completed");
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
        cy.certMail(s.a.email).then((mails) => {
          expect(mails).to.have.length(1);
          expect(mails[0].body).to.include(s.exam.title);
          expect(mails[0].links.some((l) => l.endsWith(`/certificate/${s.cert}`))).to.eq(true);
        });
        cy.certMail(s.b.email).should("have.length", 0);

        // The issued list: found by candidate, by exam and by id.
        // The Admin menu leaves the schedule's page.
        cy.section("admin", "certificates");
        board().should("not.be.visible");
        cy.location("pathname").should("eq", "/admin/certificates");
        const search = (text) => issuedPanel().find("input[type=search]").clear().type(text);
        search(s.a.email);
        issuedPanel().find("tbody tr").should("have.length", 1).within(() => {
          cy.contains("td code", s.cert);
          cy.contains("td", s.a.name);
          cy.contains("td", s.exam.title);
          cy.get("td").eq(3).invoke("text").should("match", /^\d{1,2} [A-Z][a-z]{2} \d{4}$/);
          cy.get("td").eq(4).invoke("text").should("match", /^\d{1,2} [A-Z][a-z]{2} \d{4}$/);
          cy.get("td").eq(5).should("not.have.text", "No");
        });
        // The row opens the certificate's page: its facts, linked to where
        // it came from, and the certificate as drawn.
        issuedPanel().contains("tbody tr", s.cert).click();
        cy.location("pathname").should("eq", `/admin/certificates/${s.cert}`);
        certPage().within(() => {
          cy.contains("h1", s.a.name);
          cy.contains(".page-head p code", s.cert);
          cy.contains('[role="status"]', "Loading").should("not.be.visible");
          cy.contains("a", "View").should("have.attr", "href", `/certificate/${s.cert}`).and("have.attr", "target", "_blank");
          cy.contains("a", "PDF").should("have.attr", "href", `/certificate/${s.cert}/certificate.pdf`);
          cy.get("img.cert-drawing").should("be.visible").and(($img) => expect($img[0].naturalWidth).to.be.greaterThan(0));
        });
        fact("Certificate id").should("have.class", "mono").invoke("text").invoke("trim").should("eq", s.cert);
        fact("Email").invoke("text").invoke("trim").should("eq", s.a.email);
        fact("Template").invoke("text").invoke("trim").should("eq", s.template);
        fact("Schedule").find("a").should("have.attr", "href", `/admin/schedules/${encodeURIComponent(s.schedule)}`);
        fact("Submission").find("a").should("have.attr", "href", `/admin/submissions/${s.a.submission}`);
        fact("Candidate").find("a").should("have.text", s.a.name).click();
        cy.location("pathname").should("match", /^\/admin\/users\/\d+$/);
        cy.get("#user-page").contains("h1", s.a.name);
        cy.go("back");
        certPage().contains(".page-head .crumb", "Certificates").click();
        cy.location("pathname").should("eq", "/admin/certificates");
        search(s.exam.title);
        issuedPanel().find("tbody tr").should("have.length", 1).and("contain", s.cert);
        search(s.cert.toLowerCase());
        issuedPanel().find("tbody tr").should("have.length", 1).and("contain", s.a.email);
        search(s.b.email);
        issuedPanel().find("tbody tr").should("have.length", 1).and("contain", "No certificates match.");
      });
    });
  });

  it("shows the certificate page to its holder and to staff, locked down, and to nobody else", () => {
    issued().then((s) => {
      // The page names the certificate and shows it drawn from the exam's
      // template, as SVG, with the PDF to download; both are locked down.
      const check = () => {
        cy.request(`/certificate/${s.cert}`).then((res) => {
          expect(res.status).to.eq(200);
          expect(res.body).to.include(s.a.name).and.to.include(s.exam.title).and.to.include(s.cert);
          expect(res.body).to.include(`/certificate/${s.cert}/image.svg`).and.to.include(`/certificate/${s.cert}/certificate.pdf`);
        });
        cy.request(`/certificate/${s.cert}/image.svg`).then((res) => {
          expect(res.status).to.eq(200);
          expect(res.headers["content-type"]).to.eq("image/svg+xml");
          expect(res.body).to.match(/^<svg/);
          expect(res.headers["content-security-policy"]).to.include("default-src 'none'").and.to.include("sandbox");
        });
        cy.request(`/certificate/${s.cert}/certificate.pdf`).then((res) => {
          expect(res.status).to.eq(200);
          expect(res.headers["content-type"]).to.eq("application/pdf");
          expect(res.headers["content-disposition"]).to.eq(`attachment; filename="certificate-${s.cert}.pdf"`);
          expect(res.body.slice(0, 5)).to.eq("%PDF-");
        });
      };
      check();
      cy.login(s.a.email);
      check();

      // The candidate's result page links to it.
      cy.visit(`/exam/${s.a.submission}`);
      cy.get(`a[href="/certificate/${s.cert}"]`).should("be.visible");

      // Another candidate cannot tell it exists.
      cy.login(s.b.email);
      cy.request({ url: `/certificate/${s.cert}`, failOnStatusCode: false }).its("status").should("eq", 404);
      cy.request({ url: `/certificate/${s.cert}/certificate.pdf`, failOnStatusCode: false }).its("status").should("eq", 404);
    });
  });

  it("resends a certificate by email", () => {
    issued().then((s) => {
      cy.certMail(s.a.email).should("have.length", 1);
      cy.visit("/admin/certificates");
      issuedPanel().find("input[type=search]").type(s.cert);
      issuedPanel().find("tbody tr").should("have.length", 1).and("contain", s.cert).click();
      certPage().recordAction("Email again");
      cy.toast(`Certificate emailed to ${s.a.email}`);
      certPage().contains("h1", s.a.name);

      cy.certMail(s.a.email).then((mails) => {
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
        cy.visit(`/admin/schedules/${encodeURIComponent(schedule.name)}/actions`);
        board().contains("h1", schedule.name);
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
    cy.contains("h1", "Certificate Verification");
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
        cy.contains("#verify-result [role=alert]", "No certificate found with this ID.");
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
        logPanel().find("input[type=search]").type(v.email);
        cy.dtFilter('[data-table="verifications"]', "result", "Not Found");
        logPanel().find("tbody tr").should("have.length", 1).and("contain", bogus);
        cy.dtUnfilter('[data-table="verifications"]', "result");
        logPanel()
          .find("tbody tr.dt-row")
          .should("have.length", 3)
          .then(($rows) => {
            const cells = (i) => [...$rows[i].querySelectorAll("td")].map((td) => td.textContent.trim());
            expect(cells(0).slice(1, 6)).to.deep.equal([s.cert, "Expired", s.a.name, s.exam.title, v.email]);
            expect(cells(1).slice(1, 6)).to.deep.equal([bogus, "Not Found", "—", "—", v.email]);
            expect(cells(2).slice(1, 6)).to.deep.equal([s.cert, "Valid", s.a.name, s.exam.title, v.email]);
            expect(cells(0)[6], "the verifier's address").to.match(/^[0-9a-f.:]+$/);
          });

        // A check of an id that matched nothing is shown by itself.
        logPanel().contains("tbody tr", bogus).click();
        cy.get("#adminInfoModal[open]").within(() => {
          cy.contains("dd.mono", bogus);
          cy.contains(".badge", "Not Found");
          cy.contains(".dlg-foot button", "Close").click();
        });
        // A check of the certificate opens its page, on the checks of it
        // alone: the bogus id is not among them.
        logPanel().contains("tbody tr", "Valid").click();
        cy.location("pathname").should("eq", `/admin/certificates/${s.cert}/verifications`);
        certTab("Verifications").should("have.attr", "aria-current", "page");
        cy.get('[data-table="certChecks"] tbody tr.dt-row').should("have.length", 2).and("not.contain", bogus);
        cy.get('[data-table="certChecks"] tbody tr.dt-row').first().should("contain", "Expired").and("contain", v.email);
        certPage().find(".page-head").contains(".badge", "Expired");
        // Back to the log, as it was left.
        certPage().contains(".page-head .crumb", "Certificates").click();
        logPanel().should("be.visible").find("input[type=search]").should("have.value", v.email);
      });
    });
  });
});
