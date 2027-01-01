// Admin: site settings, email templates, the outbox and partners.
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

  // The admin page holds the settings' secrets (hidden) beside every list:
  // left loose, password managers took a list's search box for the
  // username and filled in an email.
  it("keeps password managers off the lists and the settings' secrets", () => {
    cy.visit("/admin/exams");
    cy.get('[data-table="exams"] input.find').should("have.value", "").and("have.attr", "autocomplete", "off");
    cy.get('[data-table="exams"] input.find').should("have.attr", "data-bwignore");
    cy.get('input[type="password"]').should("have.length.greaterThan", 0).each(($p) => {
      expect($p.closest("form"), $p.attr("id") + " is in a form").to.have.length(1);
      expect($p.attr("autocomplete")).to.eq("new-password");
      expect($p.is("[data-bwignore]")).to.eq(true);
    });
    // Nothing outside the settings form is paired with them.
    cy.get('input[type="password"]').first().closest("form").find('[data-table]').should("not.exist");

    // Enter in a field submits nothing and saves nothing.
    cy.intercept("POST", "/api/admin/save_settings").as("save");
    cy.visit("/admin/settings");
    cy.get('[data-setting="ai"]').click();
    cy.get("#set-text-model").type("{enter}");
    cy.location("pathname").should("eq", "/admin/settings");
    cy.wait(300);
    cy.get("@save.all").should("have.length", 0);
  });

  it("limits new accounts to the allowed email domains", () => {
    cy.visit("/admin/settings");
    cy.get('[data-setting="registration"]').click();
    cy.get("#set-domains").clear().type("e2e.test, Example.ORG");
    cy.contains("button", "Save settings").click();
    cy.toast("Settings saved");
    cy.reload();
    cy.get('[data-setting="registration"]').click();
    cy.get("#set-domains").should("have.value", "e2e.test, example.org");

    cy.api("admin.create_user", { email: `${uid("out")}@elsewhere.test`, first_name: "Out", send_invite: 0 }, { raw: true }).then((res) => {
      expect(res.status).to.eq(400);
      expect(res.body.message).to.eq("Accounts with the email domain elsewhere.test are not allowed");
    });
    cy.api("admin.create_user", { email: email("in"), first_name: "In", send_invite: 0 }, { raw: true }).its("status").should("eq", 200);

    // The same rule in the Users dialog.
    cy.visit("/admin/users");
    cy.contains("button", "+ New user").click();
    cy.get("#new-user-email").type(`${uid("out")}@elsewhere.test`);
    cy.get("#new-user-first").type("Out");
    cy.get("#adminUserModal").contains("button", "Create user").click();
    cy.uiDialog().should("contain", "Accounts with the email domain elsewhere.test are not allowed");
  });

  it("names and brands the site from the App section", () => {
    const name = `Acme ${uid("site")}`;
    cy.visit("/admin/settings");
    cy.get("#set-site-name").clear().type(name);
    cy.get("#set-site-contact").clear().type("help@e2e.test");
    cy.get("#set-site-tz").clear().type("Asia/Kolkata");
    cy.get("#set-site-theme").select("system");
    cy.contains("button", "Save settings").click();
    cy.toast("Settings saved");
    cy.reload();
    cy.get("#set-site-name").should("have.value", name);
    cy.get("#set-site-tz").should("have.value", "Asia/Kolkata");
    cy.title().should("contain", name);
    cy.visit("/open-exams");
    cy.get(".site-footer").should("contain", name).and("contain", "help@e2e.test");

    // The footer is the default until one is written, and a written one is
    // a template with the site's values.
    cy.visit("/admin/settings");
    cy.contains("button", "Edit the default").click();
    cy.get("#set-site-footer").should("contain.value", "Verify a certificate")
      .clear().type("<p class=\"own-footer\">{{}{{} .SiteName }} help: {{}{{} .ContactEmail }}</p>");
    cy.contains("button", "Save settings").click();
    cy.toast("Settings saved");
    cy.visit("/open-exams");
    cy.get(".site-footer .own-footer").should("have.text", `${name} help: help@e2e.test`);
    cy.get(".site-footer").should("not.contain", "Verify a certificate");

    cy.visit("/admin/settings");
    cy.get("#set-site-footer").clear().type("{{}{{} .Nope }}");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "The footer is not a valid template");
    closeDialog();
    cy.contains("button", "Reset to default").click();
    cy.contains("button", "Save settings").click();
    cy.toast("Settings saved");
    cy.visit("/open-exams");
    cy.get(".site-footer").should("contain", "Verify a certificate");

    cy.visit("/admin/settings");
    cy.get("#set-site-tz").clear().type("Mars/Olympus");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "Unknown time zone");
    closeDialog();

    // Back to the defaults for the specs that follow.
    cy.api("admin.get_settings").then((r) => {
      cy.api("admin.save_settings", Object.assign({}, r.settings, { site: {} }));
    });
  });

  it("refuses something that is not a domain", () => {
    cy.visit("/admin/settings");
    cy.get('[data-setting="registration"]').click();
    cy.get("#set-domains").clear().type("not a domain!");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "Invalid email domain");
  });

  it("says which integrations are set up, without their values", () => {
    cy.visit("/admin/settings");
    cy.get("section.view:visible .panel-body .item-title").then(($t) => {
      expect([...$t].map((t) => t.textContent)).to.deep.eq(["App", "Registration", "Email", "AI", "Social Sharing", "Payments", "Storage", "Demo"]);
    });
    // Each block of a section says whether it is set, shown or not.
    const state = (label) => cy.contains("section.view:visible .setting-part-head", label).find(".setting-state");
    // The test server has the (fake) AI provider and nothing else.
    state("AI generation").invoke("text").should("match", /^\s*Set\s*$/);
    state("Outgoing email").should("contain.text", "Not set");
    // Recordings go to the server's disk unless told otherwise.
    state("Recordings").invoke("text").should("match", /^\s*Set\s*$/);
    state("Single sign-on (OIDC)").should("contain.text", "Not set");
    state("Online payments (Razorpay)").should("contain.text", "Not set");

    cy.get('[data-setting="ai"]').click();
    cy.contains("button", "Connect ChatGPT").should("be.visible");
    cy.contains("button", "Connect GitHub Copilot").should("be.visible");
    cy.contains("button", "Connect OpenRouter").should("be.visible");
    cy.contains("button", "Connect Hugging Face").should("be.visible");
    cy.contains("button", "Bring your own API key").should("be.visible");

    // Storage: the server's disk by default, in the directory the config
    // file names (shown, not editable); no public endpoint (browsers never
    // reach a bucket); a year's retention; a report of the disk.
    cy.get('[data-setting="storage"]').click();
    cy.contains("[data-storage-providers] button", "This server").should("have.attr", "aria-pressed", "true");
    cy.get("#set-st-path").should("have.attr", "readonly");
    cy.get("#set-st-path").invoke("val").should("match", /recordings-\d+$/);
    cy.get("#set-st-endpoint").should("not.be.visible");
    cy.get("#set-st-public").should("not.exist");
    cy.get("#set-retention").should("have.value", "365");
    cy.get("[data-storage-report]").should("contain.text", "Recordings take");
    cy.get("[data-storage-report]").should("contain.text", "Recordings are kept 365 days.");
    cy.contains("button", "Test recording storage").click();
    cy.contains('[role="status"]', "Recording storage is reachable.").should("be.visible");

    cy.get('[data-setting="email"]').click();
    cy.contains("button", "SMTP").should("be.visible");
    cy.contains("button", "Gmail API").should("be.visible");
    cy.contains("button", "Microsoft Graph").should("be.visible");

    cy.api("admin.get_settings").then((r) => {
      expect(JSON.stringify(r)).not.to.contain("e2e-fake-key");
      expect(r.configured).to.deep.eq({ ai: true, smtp: false, storage: true, oidc: false, payments: false });
      expect(r.settings.storage.provider).to.eq("filesystem");
      expect(r.settings.recording_retention_days).to.eq(365);
    });
  });

  it("chooses where recordings are kept", () => {
    cy.visit("/admin/settings");
    cy.get('[data-setting="storage"]').click();
    // From this server, whatever an earlier attempt left.
    cy.contains("[data-storage-providers] button", "This server").click();
    cy.get("#set-st-max").clear();
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").its("settings.storage.provider").should("eq", "filesystem");
    // Each provider shows the fields it needs.
    cy.contains("[data-storage-providers] button", "Cloudflare R2").click();
    cy.get("#set-st-endpoint").should("be.visible").and("have.attr", "placeholder", "https://<account id>.r2.cloudflarestorage.com");
    cy.get("#set-st-region").should("have.attr", "placeholder", "auto");
    cy.get("#set-st-admin").should("not.be.visible");
    cy.get("#set-st-path").should("not.be.visible");
    cy.contains("[data-storage-providers] button", "Garage").click();
    cy.get("#set-st-admin").should("be.visible");
    cy.get("#set-st-max").should("not.be.visible");
    cy.contains("[data-storage-providers] button", "Amazon S3").click();
    cy.get("#set-st-region").should("have.attr", "placeholder", "us-east-1");
    // An R2 bucket without its endpoint is refused, and nothing changes.
    cy.contains("[data-storage-providers] button", "Cloudflare R2").click();
    cy.get("#set-st-bucket").clear().type("invigil-recordings");
    cy.get("#set-st-access").clear().type("placeholder-access");
    cy.get("#set-st-secret").clear().type("placeholder-secret");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "r2.cloudflarestorage.com");
    closeDialog();
    cy.api("admin.get_settings").its("settings.storage.provider").should("eq", "filesystem");

    // Off: nothing is recorded, and the page says so.
    cy.contains("[data-storage-providers] button", "Off").click();
    cy.contains("Recordings are off").should("be.visible");
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").then((r) => {
      expect(r.settings.storage.provider).to.eq("none");
      expect(r.configured.storage).to.eq(false);
    });
    cy.get("[data-storage-report]").should("contain.text", "Recording storage is off.");

    // Back to this server, with a size limit, for the other specs.
    cy.contains("[data-storage-providers] button", "This server").click();
    cy.get("#set-st-max").clear().type("50GiB");
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").then((r) => {
      expect(r.settings.storage.provider).to.eq("filesystem");
      expect(r.settings.storage.max_size).to.eq("50GiB");
      expect(r.configured.storage).to.eq(true);
    });
    cy.contains("button", "Test recording storage").click();
    cy.contains('[role="status"]', "Recording storage is reachable.").should("be.visible");
  });

  it("keeps the recording retention it is given", () => {
    cy.visit("/admin/settings");
    cy.get('[data-setting="storage"]').click();
    cy.get("#set-retention").clear().type("90");
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").its("settings.recording_retention_days").should("eq", 90);
    cy.get("#set-retention").clear().type("0");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "Keep recordings for 1 to 3650 days");
    closeDialog();
    // Back to the default for the other specs.
    cy.get("#set-retention").clear().type("365");
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").its("settings.recording_retention_days").should("eq", 365);
  });
});

describe("admin: email templates", () => {
  let original;
  // A template's row in the list, by its exact id.
  // The row of one email in the list, and the page it opens.
  const templateRow = (id) =>
    cy.contains('[data-table="email"] tbody td:first-of-type', new RegExp(`^${Cypress._.escapeRegExp(id)}$`)).closest("tr");
  const page = () => cy.get("#email-page");
  const save = () => page().recordSave();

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
      cy.get('[data-table="email"] tbody tr.dt-row').should("have.length", original.length);
      templateRow(invite.id).click();
      cy.location("pathname").should("eq", `/admin/email/${encodeURIComponent(invite.id)}`);
      page().contains("h1", invite.id);
      page().contains('[role="status"]', "Loading").should("not.be.visible");
      cy.get("#email-subject").should("have.value", invite.subject).clear().type(`${marker} for you`);
      cy.get("#email-body").should("have.value", invite.body);
      // The preview, beside the wording, is of the wording as it stands,
      // before it is saved, and is drawn again as it is typed. No tabs.
      page().find(".studio-tabs").should("not.exist");
      page().find("iframe.preview").should("be.visible").and("have.attr", "sandbox", "");
      cy.get("#email-body").type("<p>Typed just now</p>", { parseSpecialCharSequences: false });
      page().find("iframe.preview").should("have.attr", "srcdoc").and("contain", "Typed just now");
      // It shows the body in the layout every email is sent in.
      page().find("iframe.preview").should("have.attr", "srcdoc").and("contain", "Sent by").and("contain", "Content-Security-Policy");
      page().contains(".panel-pad p", `${marker} for you`);
      save();
      cy.toast("Template saved");
      page().contains(".page-head p", `${marker} for you`);
      page().contains(".page-head .crumb", "Email templates").click();
      templateRow(invite.id).should("contain", `${marker} for you`);
      // The list is searched by subject as well as by name.
      cy.get('[data-table="email"] input[type=search]').type(marker);
      cy.get('[data-table="email"] tbody tr.dt-row').should("have.length", 1).and("contain", invite.id);

      cy.api("admin.create_user", { email: second, first_name: "Dua", send_invite: 1 });
      cy.mail(second).its("0.subject").should("eq", `${marker} for you`);
    });
  });

  it("refuses a template that does not parse, or an empty one", () => {
    cy.visit("/admin/email");
    cy.get('[data-table="email"] tbody tr.dt-row').first().click();
    cy.get("#email-body").clear().type("<p>Hello {{ .Name </p>", { parseSpecialCharSequences: false });
    save();
    cy.uiDialog().should("contain", "Body template error");
    closeDialog();

    cy.get("#email-subject").clear();
    save();
    cy.uiDialog().should("contain", "subject and body are required");

    // An email that is not there says so.
    cy.visit("/admin/email/no-such-template");
    page().find('[role="alert"]').should("be.visible").and("contain", "There is no email called no-such-template.");

    cy.api("admin.save_email_template", { id: "no-such-template", subject: "x", body: "y" }, { raw: true }).its("status").should("eq", 404);
  });
});

describe("admin: outbox", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("lists an email the site queued and opens it with its password link hidden", () => {
    const to = email("sent");
    cy.api("admin.create_user", { email: to, first_name: "Sena", send_invite: 1 });
    cy.mail(to).then((mails) => {
      const token = mails[0].links.map((l) => new URL(l).searchParams.get("token")).find(Boolean);
      expect(token, "the invite's token").to.be.a("string");

      cy.visit("/admin/outbox?q=" + encodeURIComponent(to));
      cy.contains("h1", "Outbox");
      cy.get('[data-table="outbox"] tbody tr.dt-row').should("have.length", 1).and("contain", mails[0].subject).and("contain", "Email").click();
      cy.location("pathname").should("eq", `/admin/outbox/${mails[0].id}`);
      cy.get("#outbox-page").contains("h1", mails[0].subject);
      cy.get("#outbox-page .facts").should("contain", to).and("contain", "Queued").and("contain", "Attempts").and("contain", "Email");
      cy.get("#outbox-page iframe.preview").should("have.attr", "sandbox", "");
      cy.get("#outbox-page iframe.preview").should("have.attr", "srcdoc")
        .and("contain", "token=hidden").and("contain", "Content-Security-Policy").and("not.contain", token);
      // Back to the list it came from, still narrowed to the one recipient.
      cy.get("#outbox-page").contains(".page-head .crumb", "Outbox").click();
      cy.location("search").should("contain", encodeURIComponent(to));
      cy.get('[data-table="outbox"] tbody tr.dt-row').should("have.length", 1);
    });
  });

  it("keeps sent messages for the days it is given, and says so on the outbox", () => {
    cy.visit("/admin/settings");
    cy.get('[data-setting="email"]').click();
    cy.get("#set-outbox-retention").should("have.value", "90").clear().type("30");
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").its("settings.outbox_retention_days").should("eq", 30);
    cy.visit("/admin/outbox");
    cy.get("[data-outbox-retention]").should("be.visible").and("contain", "deleted 30 days after");
    // Back to the default for the other specs.
    cy.visit("/admin/settings");
    cy.get('[data-setting="email"]').click();
    cy.get("#set-outbox-retention").clear().type("0");
    cy.contains("button", "Save settings").click();
    cy.uiDialog().should("contain", "Keep sent messages for 1 to 3650 days");
    closeDialog();
    cy.get("#set-outbox-retention").clear().type("90");
    cy.contains("button", "Save settings").click();
    cy.api("admin.get_settings").its("settings.outbox_retention_days").should("eq", 90);
  });

  it("says so when a message is not there", () => {
    cy.visit("/admin/outbox/999999999");
    cy.get("#outbox-page").find('[role="alert"]').should("be.visible");
  });
});

describe("admin: partners", () => {
  // The list of partners, the row of one (searched for: the list is paged),
  // the page a row opens and the dialog that makes a new one.
  const table = () => cy.get('[data-table="partners"]');
  const page = () => cy.get("#partner-page");
  const newPartner = () => cy.get("#adminNewPartnerModal[open]");
  const tab = (name) => page().contains(".studio-tabs a", name);
  const backToList = () => page().contains(".page-head .crumb", "Partners").click();
  const partnerRow = (name) => {
    cy.get('[data-table="partners"] input[type=search]').then(($in) => {
      if ($in.val() !== name) cy.wrap($in).clear({ force: true }).type(name, { force: true });
    });
    return table().contains("tbody tr", name);
  };
  const members = (name) =>
    table()
      .contains("th", "Members")
      .then(($th) => $th.parent().children("th").index($th))
      .then((i) => partnerRow(name).find("td").eq(i));
  const save = () => page().recordSave();

  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/admin/partners");
    cy.contains("h1", "Partners");
  });

  it("creates a partner in a dialog, then gives it a logo on its page", () => {
    const name = uid("Partner");
    cy.contains("button", "+ New partner").click();
    newPartner().contains("h3", "New partner");
    newPartner().contains("button", "Create partner").should("be.disabled");
    cy.get("#partner-name").type(name);
    cy.get("#new-partner-desc").type("A training company");
    newPartner().contains("button", "Create partner").click();
    cy.toast("Partner created");

    // The new partner's page.
    cy.location("pathname").should("eq", `/admin/partners/${encodeURIComponent(name)}`);
    page().contains("h1", name);
    page().contains(".page-head p", "A training company");
    page().contains('[role="status"]', "Loading").should("not.be.visible");
    cy.get("#partner-desc").should("have.value", "A training company");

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
    backToList();
    partnerRow(name).should("contain", "A training company").contains(".badge", "Active");
    members(name).should("have.text", "0");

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
    newPartner().contains("button", "Create partner").click();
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

    partnerRow(name).click();
    tab("Members").click();
    cy.location("pathname").should("eq", `/admin/partners/${encodeURIComponent(name)}/members`);
    page().contains("No members.").should("be.visible");
    cy.get('input[aria-label="Member email"]').type(who + "{enter}");
    page().contains(".item.static", "Mel Member").should("contain", who);
    tab("Members").find(".count").should("have.text", "1");
    roles().should("include", "partner");
    backToList();
    members(name).should("have.text", "1");

    // The member now works in the studio, inside this partner.
    cy.login(who);
    cy.visit("/studio/exams");
    cy.contains("h2", "Exams").contains(".badge", name);

    // One partner per person.
    cy.loginAdmin();
    cy.visit(`/admin/partners/${encodeURIComponent(other)}/members`);
    cy.get('input[aria-label="Member email"]').type(who + "{enter}");
    cy.uiDialog().should("contain", "This user already belongs to a partner");
    closeDialog();

    // A member's name leads to their page.
    cy.visit(`/admin/partners/${encodeURIComponent(name)}/members`);
    page().contains(".item.static a", "Mel Member").click();
    cy.location("pathname").should("match", /^\/admin\/users\/\d+$/);
    cy.get("#user-page").contains(".page-head p a", name);
    cy.go("back");

    page().contains(".item.static", who).contains("button", "Remove").click();
    page().contains("No members.").should("be.visible");
    roles().should("not.include", "partner");
    cy.login(who);
    cy.request({ url: "/studio/exams", followRedirect: false }).its("headers.location").should("eq", "/dashboard");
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
    partnerRow(name).click();
    page().contains("label", "Active").find("input").uncheck();
    save();
    cy.toast("Partner saved");
    page().contains("h1 .badge", "Inactive");
    backToList();
    partnerRow(name).contains(".badge", "Inactive").should("be.visible");
    // The status filter keeps it, or leaves it out.
    cy.dtFilter('[data-table="partners"]', "status", "Active");
    table().contains("td.none", "No partners match.");
    cy.dtFilter('[data-table="partners"]', "status", "Inactive");
    partnerRow(name).should("be.visible");

    offered().should("not.include", name);
  });

  it("deletes a partner after asking", () => {
    const name = uid("Partner");
    const who = email("orphan");
    cy.ensureUser({ email: who });
    cy.api("admin.save_partner", { partner_name: name });
    cy.api("admin.add_partner_user", { partner: name, email: who });
    cy.reload();

    partnerRow(name).click();
    page().recordAction("Delete");
    cy.answerDelete("Cancel");
    page().contains("h1", name);

    page().recordAction("Delete");
    cy.answerDelete("Delete");
    // Back on the list, with the partner gone.
    cy.toast("Deleted partner");
    cy.location("pathname").should("eq", "/admin/partners");
    table().contains("td.none", "No partners match.");
    // Its member is an ordinary user again.
    cy.sql("SELECT 1 FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = $1 AND r.role = 'partner'", [who]).should("have.length", 0);
  });

  it("says so when the partner does not exist", () => {
    cy.visit(`/admin/partners/${uid("Nobody")}`);
    page().find('[role="alert"]').should("be.visible").and("contain", "There is no partner called");
  });
});
