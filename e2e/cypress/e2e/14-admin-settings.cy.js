// Admin: site settings, email templates and partners.
import { email, uid } from "../support/commands";

const closeDialog = () => cy.uiDialog().find('button[aria-label="Close"]').click();

describe("admin: settings", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  afterEach(() => {
    // Leave the site open to any email domain for the specs that follow.
    cy.loginAdmin();
    cy.api("admin.get_settings").then((r) => {
      cy.api("admin.save_settings", Object.assign({}, r.settings, { allowed_email_domains: "" }));
    });
  });

  it("saves the site settings and shows them again after a reload", () => {
    const share = `I scored {score}/{max_score} in {exam_name} ${uid("s")}`;
    cy.visit("/admin/settings");
    cy.contains("h1", "Settings");
    cy.get('[data-setting="social"]').click();
    cy.get("#set-linkedin").clear().type(share, { parseSpecialCharSequences: false });
    cy.get("#set-x").clear().type("Passed {exam_name}!", { parseSpecialCharSequences: false });
    cy.get('[data-setting="ai"]').click();
    cy.get("#set-text-model").clear().type("e2e-text");
    cy.contains("button", "Save settings").click();
    cy.toast("Settings saved");

    cy.reload();
    cy.get('[data-setting="social"]').click();
    cy.get("#set-linkedin").should("have.value", share);
    cy.get("#set-x").should("have.value", "Passed {exam_name}!");
    cy.get('[data-setting="ai"]').click();
    cy.get("#set-text-model").should("have.value", "e2e-text");
  });

  it("limits new accounts to the allowed email domains", () => {
    cy.visit("/admin/settings");
    cy.get("#set-domains").clear().type("e2e.test, Example.ORG");
    cy.contains("button", "Save settings").click();
    cy.toast("Settings saved");
    cy.reload();
    cy.get("#set-domains").should("have.value", "e2e.test, example.org");

    cy.api("admin.create_user", { email: `${uid("out")}@elsewhere.test`, first_name: "Out", send_invite: 0 }, { raw: true }).then((res) => {
      expect(res.status).to.eq(400);
      expect(res.body.message).to.eq("Accounts with the email domain elsewhere.test are not allowed");
    });
    cy.api("admin.create_user", { email: email("in"), first_name: "In", send_invite: 0 }, { raw: true }).its("status").should("eq", 200);

    // The same rule in the Users dialog.
    cy.visit("/admin/users");
    cy.contains("button", "+ New user").click();
    cy.get("#user-email").type(`${uid("out")}@elsewhere.test`);
    cy.get("#user-first").type("Out");
    cy.get("#adminUserModal").contains("button", "Save").click();
    cy.uiDialog().should("contain", "Accounts with the email domain elsewhere.test are not allowed");
  });

  it("refuses something that is not a domain", () => {
    cy.visit("/admin/settings");
    cy.get("#set-domains").clear().type("not a domain!");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "Invalid email domain");
  });

  it("says which integrations are set up, without their values", () => {
    cy.visit("/admin/settings");
    cy.get("section.view:visible .panel-body .item-title").then(($t) => {
      expect([...$t].map((t) => t.textContent)).to.deep.eq(["Registration", "Email", "AI", "Social Sharing", "Payments", "Storage", "Demo"]);
    });
    // Each block of a section says whether it is set, shown or not.
    const state = (label) => cy.contains("section.view:visible .setting-part-head", label).find(".setting-state");
    // The test server has the (fake) AI provider and nothing else.
    state("AI generation").invoke("text").should("match", /^\s*Set\s*$/);
    state("Outgoing email").should("contain.text", "Not set");
    state("Recordings bucket (S3)").should("contain.text", "Not set");
    state("Single sign-on (OIDC)").should("contain.text", "Not set");
    state("Online payments (Razorpay)").should("contain.text", "Not set");

    cy.get('[data-setting="ai"]').click();
    cy.contains("button", "Connect ChatGPT").should("be.visible");
    cy.contains("button", "Connect GitHub Copilot").should("be.visible");
    cy.contains("button", "Connect OpenRouter").should("be.visible");
    cy.contains("button", "Connect Hugging Face").should("be.visible");
    cy.contains("button", "Bring your own API key").should("be.visible");

    cy.get('[data-setting="email"]').click();
    cy.contains("button", "SMTP").should("be.visible");
    cy.contains("button", "Gmail API").should("be.visible");
    cy.contains("button", "Microsoft Graph").should("be.visible");

    cy.api("admin.get_settings").then((r) => {
      expect(JSON.stringify(r)).not.to.contain("e2e-fake-key");
      expect(r.configured).to.deep.eq({ ai: true, smtp: false, storage: false, oidc: false, payments: false });
    });
  });
});

describe("admin: email templates", () => {
  let original;
  // A template's row in the list, by its exact id.
  const templateItem = (id) =>
    cy.contains("section.view:visible .panel-body .item-title", new RegExp(`^${Cypress._.escapeRegExp(id)}$`)).closest(".item");

  beforeEach(() => {
    cy.loginAdmin();
    cy.api("admin.get_email_templates").then((list) => {
      original = list;
    });
  });

  afterEach(() => {
    cy.loginAdmin();
    original.forEach((t) => cy.api("admin.save_email_template", t));
  });

  it("changes the wording of the invite email", () => {
    // Which template is the invite: send one and match its subject.
    const first = email("mail1");
    const second = email("mail2");
    cy.api("admin.create_user", { email: first, first_name: "Una", send_invite: 1 });
    cy.mail(first).then((mails) => {
      const subject = mails[0].subject;
      const invite = original.find((t) => t.subject.replace(/\{\{\s*\.SiteName\s*\}\}/g, "Invigil") === subject);
      expect(invite, `the template behind "${subject}"`).to.exist;
      const marker = uid("Subject");

      cy.visit("/admin/email");
      cy.contains("h1", "Email templates");
      cy.get("section.view:visible .panel-body .item").should("have.length", original.length);
      templateItem(invite.id).click();
      cy.contains("section.view:visible h2", invite.id);
      cy.get("#email-subject").should("have.value", invite.subject).clear().type(`${marker} for you`);
      cy.get("#email-body").should("have.value", invite.body);
      cy.contains("section.view:visible button", "Save template").click();
      cy.toast("Template saved");
      templateItem(invite.id).should("contain", `${marker} for you`);

      cy.api("admin.create_user", { email: second, first_name: "Dua", send_invite: 1 });
      cy.mail(second).its("0.subject").should("eq", `${marker} for you`);
    });
  });

  it("refuses a template that does not parse, or an empty one", () => {
    cy.visit("/admin/email");
    cy.get("section.view:visible .panel-body .item").first().click();
    cy.get("#email-body").clear().type("<p>Hello {{ .Name </p>", { parseSpecialCharSequences: false });
    cy.contains("section.view:visible button", "Save template").click();
    cy.uiDialog().should("contain", "Body template error");
    closeDialog();

    cy.get("#email-subject").clear();
    cy.contains("section.view:visible button", "Save template").click();
    cy.uiDialog().should("contain", "subject and body are required");

    cy.api("admin.save_email_template", { id: "no-such-template", subject: "x", body: "y" }, { raw: true }).its("status").should("eq", 404);
  });
});

describe("admin: partners", () => {
  const partnerItem = (name) => cy.contains("section.view:visible .panel-body .item", name);
  const save = () => cy.contains("section.view:visible .actions button", "Save").click();

  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/admin/partners");
    cy.contains("h1", "Partners");
  });

  it("creates a partner with a logo", () => {
    const name = uid("Partner");
    cy.contains("button", "+ New partner").click();
    cy.contains("h2", "New partner");
    save();
    cy.uiDialog().should("contain", "Partner name is required");
    closeDialog();

    cy.get("#partner-name").type(name);
    cy.get("#partner-desc").type("A training company");

    // Only images are taken. The page shows the refusal in a dialog and
    // then leaves its promise rejected; that is not what this test is about.
    cy.on("uncaught:exception", (err) => !/Only PNG, JPEG, GIF and WebP/.test(err.message));
    cy.get("#partner-logo").selectFile({ contents: Cypress.Buffer.from("just text"), fileName: "logo.png", mimeType: "image/png" });
    cy.uiDialog().should("contain", "Only PNG, JPEG, GIF and WebP images can be uploaded");
    closeDialog();

    cy.get("#partner-logo").selectFile("cypress/fixtures/pixel.png");
    cy.toast("Logo uploaded. Save to keep it.");
    cy.get('img[alt="Partner logo"]').should("be.visible").and("have.attr", "src").and("match", /^\/uploads\/.+\.png$/);
    save();
    cy.toast("Partner saved");
    partnerItem(name).should("contain", "0 members");

    cy.api("admin.get_partners").then((list) => {
      const p = list.find((x) => x.name === name);
      expect(p.description).to.eq("A training company");
      expect(p.is_active).to.eq(true);
      cy.request(p.logo).then((res) => {
        expect(res.status).to.eq(200);
        expect(res.headers["content-type"]).to.eq("image/png");
      });
    });

    cy.contains("button", "+ New partner").click();
    cy.get("#partner-name").type(name);
    save();
    cy.uiDialog().should("contain", `A partner named ${name} already exists`);
  });

  it("adds and removes members, who get and lose the partner role", () => {
    const name = uid("Partner");
    const other = uid("Partner");
    const who = email("member");
    cy.ensureUser({ email: who, first_name: "Mel", last_name: "Member" });
    cy.api("admin.save_partner", { partner_name: name });
    cy.api("admin.save_partner", { partner_name: other });
    cy.reload();

    const roles = () =>
      cy.sql("SELECT role FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = $1", [who]).then((rows) => rows.map((r) => r.role));

    partnerItem(name).click();
    cy.contains("No members.").should("be.visible");
    cy.get('input[aria-label="Member email"]').type(who + "{enter}");
    cy.contains("section.view:visible .item.static", "Mel Member").should("contain", who);
    partnerItem(name).should("contain", "1 members");
    roles().should("include", "partner");

    // The member now works in the studio, inside this partner.
    cy.login(who);
    cy.visit("/studio");
    cy.contains("h1", "Exams").contains(".badge", name);

    // One partner per person.
    cy.loginAdmin();
    cy.visit("/admin/partners");
    partnerItem(other).click();
    cy.get('input[aria-label="Member email"]').type(who + "{enter}");
    cy.uiDialog().should("contain", "This user already belongs to a partner");
    closeDialog();

    partnerItem(name).click();
    cy.contains("section.view:visible .item.static", who).contains("button", "Remove").click();
    cy.contains("No members.").should("be.visible");
    roles().should("not.include", "partner");
    cy.login(who);
    cy.request({ url: "/studio", failOnStatusCode: false }).its("status").should("eq", 403);
  });

  it("marks a partner inactive, which takes it off the exam editor's list", () => {
    const name = uid("Partner");
    cy.api("admin.save_partner", { partner_name: name });
    cy.reload();

    const offered = () => {
      cy.visit("/studio/exams");
      cy.contains("button", "+ New exam").click();
      cy.get("#examEditorModal").contains("[role=tab]", "Partner").click();
      return cy.get("#exam-partner option").then(($o) => [...$o].map((o) => o.value));
    };
    offered().should("include", name);

    cy.visit("/admin/partners");
    partnerItem(name).click();
    cy.contains("section.view:visible label", "Active").find("input").uncheck();
    save();
    cy.toast("Partner saved");
    partnerItem(name).contains(".badge", "Inactive").should("be.visible");

    offered().should("not.include", name);
  });

  it("deletes a partner after asking", () => {
    const name = uid("Partner");
    const who = email("orphan");
    cy.ensureUser({ email: who });
    cy.api("admin.save_partner", { partner_name: name });
    cy.api("admin.add_partner_user", { partner: name, email: who });
    cy.reload();

    partnerItem(name).click();
    cy.contains("section.view:visible .actions button", "Delete").click();
    cy.confirmDialog("No");
    partnerItem(name).should("exist");

    cy.contains("section.view:visible .actions button", "Delete").click();
    cy.confirmDialog("Yes");
    cy.contains("section.view:visible .panel-body .item", name).should("not.exist");
    cy.contains("Select a partner").should("be.visible");
    // Its member is an ordinary user again.
    cy.sql("SELECT 1 FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = $1 AND r.role = 'partner'", [who]).should("have.length", 0);
  });
});
