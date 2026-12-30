// Admin > Users: accounts, roles, invites, enabling and the CSV import; a
// user's own page with its tabs.
import { email, uid, PASSWORD } from "../support/commands";
import { choiceExam } from "../support/ops";

const row = (who) => cy.contains("section.view:visible tbody tr", who);
const USERS = '[data-table="users"]';
// A user's page, and its parts.
const page = () => cy.get("#user-page");
const tab = (name) => page().contains(".studio-tabs a", name);
const backToList = () => page().contains(".record-back a", "Users").click();

function searchFor(text) {
  cy.get(`${USERS} input[type=search]`).clear().type(text);
}

describe("admin: users", () => {
  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/admin/users");
    cy.contains("h1", "Users");
  });

  it("lists accounts with their roles and filters them", () => {
    const tag = uid("flt");
    const cand = `${tag}-c@e2e.test`;
    const proc = `${tag}-p@e2e.test`;
    cy.ensureUser({ email: cand, first_name: "Cora", last_name: tag });
    cy.ensureUser({ email: proc, first_name: "Pat", last_name: tag, roles: ["proctor", "evaluator"] });
    cy.reload();

    // Searched for: the table shows 20 accounts, and other specs add more.
    searchFor(Cypress.expose("adminEmail"));
    row(Cypress.expose("adminEmail")).within(() => {
      cy.contains(".badge", "admin");
      cy.contains(".badge", "Active");
    });

    // By name, then narrowed by role.
    searchFor(tag);
    cy.get("section.view:visible tbody tr").should("have.length", 2);
    row(proc).within(() => {
      cy.contains("td", `Pat ${tag}`);
      cy.contains(".badge", "proctor");
      cy.contains(".badge", "evaluator");
      cy.contains("td", "Never");
    });
    cy.dtFilter(USERS, "roles", "proctor");
    cy.get("section.view:visible tbody tr").should("have.length", 1).and("contain", proc);
    cy.dtFilter(USERS, "roles", "candidate");
    cy.get("section.view:visible tbody tr").should("have.length", 1).and("contain", cand);

    searchFor("no-such-user-anywhere");
    cy.contains("td.none", "No users match.");
  });

  it("creates a user with an invite, and the invited user sets a password", () => {
    const who = email("invite");
    cy.contains("button", "+ New user").click();
    cy.get("#adminUserModal").should("have.attr", "open");
    cy.get("#adminUserModal").within(() => {
      cy.contains("h3", "New user");
      cy.contains("button", "Create user").should("be.disabled");
      cy.get("#new-user-email").type(who);
      cy.get("#new-user-first").type("Ivy");
      cy.get("#new-user-last").type("Invited");
      // A new user is a candidate unless told otherwise.
      cy.get('input[type=checkbox][value="candidate"]').should("be.checked");
      cy.get('input[type=checkbox][value="evaluator"]').check();
      cy.contains("label", "Email a link to set a password").find("input").should("be.checked");
      cy.contains("button", "Create user").click();
    });
    cy.toast("User created");
    cy.get("#adminUserModal").should("not.have.attr", "open");

    // The new user's page opens, at their id: no email in the address.
    cy.location("pathname").should("match", /^\/admin\/users\/\d+$/);
    page().contains("h1", "Ivy Invited");
    page().contains(".page-head p", who);
    page().contains('[role="status"]', "Loading").should("not.be.visible");
    tab("Roles").find(".count").should("have.text", "2");

    backToList();
    searchFor(who);
    row(who).within(() => {
      cy.contains("td", "Ivy Invited");
      cy.contains(".badge", "candidate");
      cy.contains(".badge", "evaluator");
    });

    cy.mail(who).should((mails) => {
      expect(mails).to.have.length(1);
      expect(mails[0].body).to.contain("Ivy");
    });
    cy.mailLink(who, /set-password\?token=/).then((link) => {
      cy.logout();
      cy.visit(link);
      cy.contains(`Choose a password for ${who}.`);
      cy.get("#password").type(PASSWORD);
      cy.get("#confirm").type(PASSWORD);
      cy.contains("button", "Save password").click();
      // An evaluator lands on the studio's overview.
      cy.location("pathname").should("eq", "/studio");
      cy.get(".user-email").should("have.text", who);
    });

    // The first sign-in shows in the list.
    cy.loginAdmin();
    cy.visit("/admin/users");
    searchFor(who);
    row(who).should("not.contain", "Never");
  });

  it("creates a user without an invite when asked not to send one", () => {
    const who = email("quiet");
    cy.contains("button", "+ New user").click();
    cy.get("#adminUserModal").within(() => {
      cy.get("#new-user-email").type(who);
      cy.get("#new-user-first").type("Quinn");
      cy.contains("label", "Email a link to set a password").find("input").uncheck();
      cy.contains("button", "Create user").click();
    });
    cy.toast("User created");
    page().contains("h1", "Quinn");
    cy.mail(who).should("have.length", 0);
    cy.sql("SELECT password_hash FROM users WHERE email = $1", [who]).its("0.password_hash").should("eq", "");
  });

  it("refuses a duplicate or malformed email and keeps the dialog open", () => {
    cy.contains("button", "+ New user").click();
    cy.get("#new-user-email").type(Cypress.expose("adminEmail"));
    cy.get("#new-user-first").type("Again");
    cy.get("#adminUserModal").contains("button", "Create user").click();
    cy.uiDialog().should("contain", "already exists").find('button[aria-label="Close"]').click();
    cy.get("#adminUserModal").should("have.attr", "open");

    // The browser's own check stops a malformed address; the server's
    // stops what gets past it.
    cy.get("#new-user-email").clear().type("not-an-email@");
    cy.get("#adminUserModal").contains("button", "Create user").click();
    cy.get("#new-user-email").then(($i) => expect($i[0].validity.valid).to.eq(false));
    cy.api("admin.create_user", { email: "not-an-email" }, { raw: true }).its("body.message").should("contain", "Invalid email address");
  });

  it("edits a user's name and roles on their page, a tab for each", () => {
    const who = email("edit");
    cy.ensureUser({ email: who, first_name: "Eddy", last_name: "Before" });
    searchFor(who);
    row(who).click();
    cy.location("pathname").should("match", /^\/admin\/users\/\d+$/);
    page().within(() => {
      cy.contains("h1", "Eddy Before");
      cy.get("#user-email").should("be.disabled").and("have.value", who);
      cy.get("#user-last").clear().type("After");
    });
    // Roles are their own tab, saved with the details.
    tab("Roles").click();
    cy.location("pathname").should("match", /^\/admin\/users\/\d+\/roles$/);
    page().within(() => {
      cy.get('input[type=checkbox][value="proctor"]').check();
      cy.get('input[type=checkbox][value="manager"]').check();
      cy.get('input[type=checkbox][value="candidate"]').uncheck();
      cy.contains(".panel-foot button", "Save").click();
    });
    cy.toast("User saved");
    page().contains("h1", "Eddy After");
    backToList();
    row(who).within(() => {
      cy.contains("td", "Eddy After");
      cy.contains(".badge", "proctor");
      cy.contains(".badge", "manager");
      cy.contains(".badge", "candidate").should("not.exist");
    });
    cy.sql(
      "SELECT array_agg(role ORDER BY role) AS roles FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = $1",
      [who]
    )
      .its("0.roles")
      .should("eq", "{manager,proctor}");

    // The new roles count at once: the studio opens for the new manager.
    cy.login(who);
    cy.visit("/studio");
    cy.contains("h1", "Studio");
  });

  it("disables an account, which signs the user out for good, and enables it again", () => {
    const who = email("toggle");
    cy.ensureUser({ email: who });
    const setEnabled = (on) => {
      searchFor(who);
      row(who).click();
      page().within(() => {
        const box = cy.contains("label", "Account enabled").find("input");
        if (on) box.check();
        else box.uncheck();
        cy.contains(".panel-foot button", "Save").click();
      });
      cy.toast("User saved");
    };

    setEnabled(false);
    page().contains("h1 .badge", "Disabled");
    backToList();
    row(who).contains(".badge", "Disabled");
    cy.logout();
    cy.api("auth.login", { email: who, password: PASSWORD }, { raw: true }).its("status").should("be.gte", 400);

    cy.loginAdmin();
    cy.visit("/admin/users");
    setEnabled(true);
    page().find("h1 .badge").should("not.be.visible");
    backToList();
    row(who).contains(".badge", "Active");
    cy.logout();
    cy.api("auth.login", { email: who, password: PASSWORD }, { raw: true }).its("status").should("eq", 200);
  });

  it("does not let an admin disable or demote themselves", () => {
    const me = Cypress.expose("adminEmail");
    searchFor(me);
    row(me).click();
    page().contains("label", "Account enabled").find("input").should("be.disabled");
    tab("Roles").click();
    page().within(() => {
      cy.get('input[type=checkbox][value="admin"]').uncheck();
      cy.contains(".panel-foot button", "Save").click();
    });
    cy.uiDialog().should("contain", "You cannot remove your own admin role");
    cy.api("admin.get_users", { search: me }).its("users.0.roles").should("include", "admin");

    cy.api("admin.get_users", { search: me }).then((r) => {
      cy.api("admin.set_user_enabled", { user: r.users[0].id, enabled: 0 }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.eq("You cannot disable your own account");
      });
    });
  });

  it("sends a password link on request", () => {
    const who = email("relink");
    cy.ensureUser({ email: who });
    searchFor(who);
    row(who).click();
    page().contains("button", "Send password link").click();
    cy.toast("Password link sent");
    cy.mailLink(who, /set-password\?token=/).should("contain", "/set-password?token=");
  });

  it("lists a user's own attempts on their Submissions tab", () => {
    const s = {};
    cy.ensureUser({ email: email("subs"), first_name: "Sam" }).then((u) => (s.user = u));
    choiceExam(1).then((made) => cy.seedSchedule(made.exam.name)).then((x) => {
      s.schedule = x.name;
      cy.addCandidates(s.schedule, [s.user.email]);
    });
    // Someone whose email holds this one is not this user.
    cy.then(() => {
      const lookalike = "x" + s.user.email;
      cy.ensureUser({ email: lookalike });
      cy.addCandidates(s.schedule, [lookalike]);
      cy.api("admin.get_users", { search: s.user.email }).then((r) => {
        const id = r.users.find((u) => u.email === s.user.email).id;
        cy.visit(`/admin/users/${id}/submissions`);
      });
    });
    tab("Submissions").should("have.attr", "aria-current", "page");
    cy.then(() => {
      cy.get('[data-table="userSubs"] tbody tr.dt-row').should("have.length", 1).and("contain", s.schedule).and("contain", "Registered");
    });
    // A row opens the attempt's page.
    cy.get('[data-table="userSubs"] tbody tr.dt-row').first().click();
    cy.location("pathname").should("match", /^\/admin\/submissions\/.+/);
    cy.get("#submission-page").contains("h1", "Sam");
  });

  it("says so when the user does not exist", () => {
    cy.visit("/admin/users/999999999");
    page().find('[role="alert"]').should("be.visible").and("contain", "This user cannot be shown");
  });

  it("imports users from a CSV file and reports each row that failed", () => {
    const tag = uid("csv");
    const existing = `${tag}-old@e2e.test`;
    cy.ensureUser({ email: existing });
    const csv = [
      "email,first_name,last_name,roles",
      `${tag}-a@e2e.test,Ada,Import,`,
      `${tag}-b@e2e.test,Ben,Import,proctor evaluator`,
      `${existing},Old,Timer,`,
      `not-an-email,Bad,Row,`,
      `${tag}-c@e2e.test,Cy,Import,wizard`,
    ].join("\n");

    cy.contains("button", "Import CSV").click();
    cy.get("#adminImportModal").should("have.attr", "open");
    cy.get("#adminImportModal")
      .contains("a", "Download the template")
      .should("have.attr", "href").and("match", /^\/static\/templates\/users\.csv\?v=/)
      .then((href) => cy.request(href).its("body").should("match", /^email,first_name,last_name,roles\n/));
    cy.get("#import-file").selectFile({ contents: Cypress.Buffer.from(csv), fileName: "users.csv", mimeType: "text/csv" });
    cy.get("#adminImportModal").within(() => {
      // The users are created by the background worker; the dialog follows it.
      cy.contains("p.import-summary", "created").should(($p) => {
        expect($p.text().replace(/\s+/g, " ")).to.contain("2 created, 1 already existed, 2 not imported.");
      });
      cy.contains("tr", "not-an-email").should("contain", "5").and("contain", "Invalid email address");
      cy.contains("tr", `${tag}-c@e2e.test`).should("contain", "6").and("contain", "Unknown role: wizard");
      cy.contains("button", "Close").click();
    });

    searchFor(tag);
    cy.get("section.view:visible tbody tr").should("have.length", 3);
    row(`${tag}-a@e2e.test`).contains(".badge", "candidate");
    row(`${tag}-b@e2e.test`).within(() => {
      cy.contains(".badge", "proctor");
      cy.contains(".badge", "evaluator");
    });
    // New users are invited; the one that existed is left alone.
    cy.mail(`${tag}-a@e2e.test`).should("have.length", 1);
    cy.mail(existing).should("have.length", 0);
  });

  it("shows an import that is still running when the dialog is reopened", () => {
    // An import nobody is running: a worker that died left it behind, a moment ago.
    cy.sql(
      `INSERT INTO bulk_imports (status, csv, total, processed, existing)
       VALUES ('Running', E'email\\ngone@e2e.test\\nlate@e2e.test\\n', 2, 1, 1) RETURNING id`
    );
    cy.contains("button", "Import CSV").click();
    cy.get("#adminImportModal").within(() => {
      cy.contains(".import-progress", "Importing").should(($p) => {
        expect($p.text().replace(/\s+/g, " ")).to.contain("1 of 2 users");
      });
      cy.get("#import-file").should("be.disabled");
    });
    // Out of the way of the other tests.
    cy.sql(`UPDATE bulk_imports SET status = 'Failed', csv = '' WHERE status = 'Running' RETURNING id`);
  });

  it("refuses a file that is not a user list", () => {
    cy.contains("button", "Import CSV").click();
    cy.get("#import-file").selectFile({ contents: Cypress.Buffer.from("name\nSomebody\n"), fileName: "bad.csv", mimeType: "text/csv" });
    cy.get("#adminImportModal [role=alert]").should("be.visible").and("contain", 'one must be "email"');
  });

  it("pages through a long list, by the page size chosen", () => {
    // More than two pages of 20: add users straight to the database.
    const tag = uid("page");
    cy.sql(
      `INSERT INTO users (email, first_name, full_name)
       SELECT $1 || '-' || n || '@e2e.test', 'Page', 'Page ' || n FROM generate_series(1, 55) n RETURNING id`,
      [tag]
    );
    cy.reload();
    searchFor(tag);
    const foot = () => cy.get(`${USERS} .dt-foot`);
    const prev = () => foot().find('button[aria-label="Previous page"]');
    const next = () => foot().find('button[aria-label="Next page"]');
    cy.get("section.view:visible tbody tr").should("have.length", 20);
    foot().should("contain", "55 rows").and("contain", "Page 1 of 3");
    prev().should("be.disabled");
    next().click();
    foot().should("contain", "Page 2 of 3");
    // The page is in the address, so a reload stays on it.
    cy.location("search").should("contain", "page=2");
    cy.reload();
    foot().should("contain", "Page 2 of 3");
    cy.get(`${USERS} input[type=search]`).should("have.value", tag);

    // A larger page starts again from the first row.
    cy.dtSize(USERS, 50);
    cy.get("section.view:visible tbody tr").should("have.length", 50);
    foot().should("contain", "Page 1 of 2");
    next().click();
    foot().should("contain", "Page 2 of 2");
    cy.get("section.view:visible tbody tr").should("have.length", 5);
    next().should("be.disabled");
    // Back returns to the page before.
    cy.go("back");
    foot().should("contain", "Page 1 of 2");
    cy.get("section.view:visible tbody tr").should("have.length", 50);
  });

  it("sorts by a column, both ways, and filters by status", () => {
    const tag = uid("sort");
    ["b", "c", "a"].forEach((x) => cy.ensureUser({ email: `${tag}-${x}@e2e.test`, first_name: x.toUpperCase(), last_name: tag }));
    cy.reload();
    searchFor(tag);
    const emails = (...want) =>
      cy.get("section.view:visible tbody tr.dt-row").should(($rows) => {
        expect($rows.toArray().map((r) => r.cells[1].innerText.trim())).to.deep.eq(want.map((x) => `${tag}-${x}@e2e.test`));
      });
    const head = () => cy.contains("section.view:visible th", "Email");
    // As created, newest first.
    emails("a", "c", "b");
    cy.dtSort(USERS, "Email", "asc");
    head().should("have.attr", "aria-sort", "ascending");
    emails("a", "b", "c");
    cy.dtSort(USERS, "Email", "desc");
    head().should("have.attr", "aria-sort", "descending");
    emails("c", "b", "a");
    // Clearing the sort puts the list back in its own order.
    cy.dtSort(USERS, "Email", "");
    head().should("not.have.attr", "aria-sort");
    emails("a", "c", "b");

    cy.api("admin.get_users", { search: `${tag}-b` }).then((r) => cy.api("admin.set_user_enabled", { user: r.users[0].id, enabled: 0 }));
    cy.dtFilter(USERS, "enabled", "Disabled");
    emails("b");
    cy.get(`${USERS} .dt-bar`).should("contain", "Status").and("contain", "Disabled");
    cy.dtFilter(USERS, "enabled", "Active");
    emails("a", "c");
    // "Reset" drops the search and the filters together.
    cy.dtReset(USERS);
    cy.get(`${USERS} input[type=search]`).should("have.value", "");
    cy.get(`${USERS} .dt-bar [data-a=edit]`).should("not.exist");
  });
});
