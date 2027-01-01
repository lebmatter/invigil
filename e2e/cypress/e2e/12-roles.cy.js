// Who can reach what: every role against every area of the site.
import { email, uid } from "../support/commands";

const tag = uid("role");
const users = {
  candidate: `${tag}-candidate@e2e.test`,
  proctor: `${tag}-proctor@e2e.test`,
  evaluator: `${tag}-evaluator@e2e.test`,
  partner: `${tag}-partner@e2e.test`,
  manager: `${tag}-manager@e2e.test`,
  admin: `${tag}-admin@e2e.test`,
};
const partnerName = `${tag} Partner`;

// What each page answers: 200, or a redirect to /dashboard for a page the
// role has no part in, which sends a candidate on to My exams and everyone
// else to the studio's overview.
const OK = 200;
const HOME = "/dashboard";
const pages = {
  //                      candidate     proctor evaluator partner manager admin
  "/dashboard":           ["/my-exams", "/studio", "/studio", "/studio", "/studio", "/studio"],
  "/my-exams":            [OK,          OK,     OK,       OK,     OK,     OK],
  "/profile":             [OK,          OK,     OK,       OK,     OK,     OK],
  "/open-exams":          [OK,          OK,     OK,       OK,     OK,     OK],
  "/exam":                [OK,          OK,     OK,       OK,     OK,     OK],
  "/studio":              [HOME,        OK,     OK,       OK,     OK,     OK],
  "/studio/questions":    [HOME,        HOME,   HOME,     OK,     OK,     OK],
  "/calendar":            [HOME,        HOME,   HOME,     OK,     OK,     OK],
  "/monitor":             [HOME,        HOME,   HOME,     OK,     OK,     OK],
  "/proctor":             [HOME,    OK,     HOME,     HOME,   OK,     OK],
  "/evaluate":            [HOME,    HOME,   OK,       HOME,   OK,     OK],
  "/analyse":             [HOME,    HOME,   HOME,     OK,     OK,     OK],
  "/exam-analytics":      [HOME,    HOME,   HOME,     "/analyse", "/analyse", "/analyse"],
  "/partner":             [404,     404,    404,      404,    404,    404],
  "/admin":               [HOME,    HOME,   HOME,     HOME,   HOME,   OK],
  "/admin/users":         [HOME,    HOME,   HOME,     HOME,   HOME,   OK],
  "/admin/settings":      [HOME,    HOME,   HOME,     HOME,   HOME,   OK],
  "/admin/certificate-templates": [HOME, HOME, HOME,   HOME,   HOME,   OK],
  "/studio/certificates": [HOME,        HOME,   HOME,     "/studio", OK,  OK],
};

// The same for the API: 200 or the status of the refusal.
const calls = {
  //                                    candidate proctor evaluator partner manager admin
  "admin.get_users":                    [403,     403,    403,      403,    403,    200],
  "admin.get_settings":                 [403,     403,    403,      403,    403,    200],
  "admin.get_schedules":                [403,     403,    403,      403,    403,    200],
  "admin.get_certificate_templates":    [403,     403,    403,      403,    403,    200],
  "studio.get_certificate_templates":   [403,     403,    403,      403,    200,    200],
  "studio.get_exams":                   [403,     403,    403,      200,    200,    200],
  "studio.get_batches":                 [403,     403,    403,      200,    200,    200],
  "studio.search_examiners":            [403,     403,    403,      403,    200,    200],
  "quizstudio.get_quiz_list":           [403,     403,    403,      200,    200,    200],
  "monitor.get_live":                   [403,     403,    403,      200,    200,    200],
  "proctor.get_proctor_candidates":     [403,     200,    403,      403,    200,    200],
  "analyse.get":                        [403,     403,    403,      200,    200,    200],
  "analytics.get_schedule_comparison":  [404,     404,    404,      404,    404,    404],
};

const order = ["candidate", "proctor", "evaluator", "partner", "manager", "admin"];

describe("roles", () => {
  before(() => {
    cy.loginAdmin();
    order.forEach((role) => {
      // A partner user gets the role by joining a partner, below.
      cy.ensureUser({ email: users[role], first_name: role, last_name: "Role", roles: role === "partner" ? ["candidate"] : [role] });
    });
    cy.api("admin.save_partner", { partner_name: partnerName });
    cy.api("admin.add_partner_user", { partner: partnerName, email: users.partner });
  });

  order.forEach((role, i) => {
    describe(role, () => {
      beforeEach(() => {
        cy.login(users[role]);
      });

      it("reaches its own pages and no others", () => {
        Object.keys(pages).forEach((path) => {
          const want = pages[path][i];
          cy.request({ url: path, followRedirect: false, failOnStatusCode: false }).then((res) => {
            if (typeof want === "number") {
              expect(res.status, `${role} GET ${path}`).to.eq(want);
            } else {
              expect(res.status, `${role} GET ${path}`).to.eq(302);
              expect(res.headers.location, `${role} GET ${path} goes to`).to.eq(want);
            }
          });
        });
      });

      it("is held to its own API groups", () => {
        Object.keys(calls).forEach((method) => {
          cy.api(method, { query: "ro", exam_name: "no-such-exam" }, { raw: true }).then((res) => {
            expect(res.status, `${role} ${method}`).to.eq(calls[method][i]);
          });
        });
      });

      it("sees its own header and overview", () => {
        if (role === "candidate") {
          // A candidate has no sections: Open exams and My exams are in the
          // account menu, and the header has no links of its own.
          cy.visit("/dashboard");
          cy.location("pathname").should("eq", "/my-exams");
          cy.get(".user-email").should("have.text", users[role]);
          cy.get("aside").should("not.exist");
          cy.get("header .site-nav").should("not.exist");
          cy.get("#user-menu").contains("a", "Open exams").should("have.attr", "href", "/open-exams");
          cy.contains("h1", "My exams");
          return;
        }
        cy.visit("/dashboard");
        cy.location("pathname").should("eq", "/studio");
        cy.get(".user-email").should("have.text", users[role]);
        const runs = ["partner", "manager", "admin"].includes(role);
        // Studio is everyone's home; its sections are tabs on its own page,
        // and those who only proctor or evaluate have the Overview alone.
        cy.get("aside").should("not.exist");
        cy.get(".site-nav a[data-studio]").should("have.length", 1).and("have.attr", "aria-current", "page");
        cy.get(".site-nav").contains("a", "My exams").should("not.exist");
        cy.get("#user-menu").contains("a", "My exams").should("have.attr", "href", "/my-exams");
        cy.get("#user-menu").contains("a", "Open exams").should("have.attr", "href", "/open-exams");
        cy.get("#user-menu a[href='/calendar']").should(runs ? "exist" : "not.exist");
        cy.get(".site-nav a[href='/monitor']").should(runs ? "exist" : "not.exist");
        cy.get(".site-nav a[href='/analyse']").should(runs ? "exist" : "not.exist");
        cy.get(".site-nav a[href='/proctor']").should(role === "proctor" ? "exist" : "not.exist");
        cy.get(".site-nav a[href='/evaluate']").should(role === "evaluator" ? "exist" : "not.exist");
        // Trainings and Certificates (the site's templates) are tabs for staff only.
        const staff = ["manager", "admin"].includes(role);
        cy.get(".studio-tabs a").should("have.length", staff ? 7 : runs ? 5 : 1);
        cy.get('.site-nav a[data-nav="studio"]').should("not.exist");
        // The menu of the rest: Admin for an admin, More for a manager or partner.
        const menu = { admin: "Admin", manager: "More", partner: "More" }[role];
        if (menu) cy.get("button[popovertarget=site-more]").should("contain.text", menu);
        else cy.get("button[popovertarget=site-more]").should("not.exist");
        // Exams, Question categories, Questions, Trainings, Quick quizzes,
        // Schedules, Submissions, Certificates, Payments, Partners, Teams,
        // Users, Settings, Email templates, Outbox and Certificate templates.
        cy.get('#site-more a[data-nav="admin"]').should("have.length", role === "admin" ? 16 : 0);
        if (role === "admin") cy.get('#site-more a[href="/admin/outbox"], #site-more a[href="/admin/trainings"], #site-more a[href="/admin/quizzes"]').should("have.length", 3);

        const subheading = {
          proctor: "Your assigned candidates",
          evaluator: "Your assigned candidates",
          partner: `For ${partnerName}`,
          manager: "Exams that belong to no team",
        }[role];
        if (subheading) cy.contains(".page-head p", subheading);
        else cy.get(".page-head p").should("not.exist");

        // A section for each role held; activity for everyone.
        // Admin has no section on the overview: its counts are in the Admin menu.
        cy.get("#admin").should("not.exist");
        cy.get("#site-more .nav-count").should(role === "admin" ? "exist" : "not.exist");
        cy.get("#authoring").should(runs ? "exist" : "not.exist");
        cy.get("#proctoring").should(role === "proctor" ? "exist" : "not.exist");
        cy.get("#evaluation").should(role === "evaluator" ? "exist" : "not.exist");
        cy.get("#analysis").should("exist");
      });
    });
  });

  it("sends a candidate who opens the studio or admin to My exams", () => {
    cy.login(users.candidate);
    ["/studio", "/calendar", "/admin"].forEach((path) => {
      cy.visit(path);
      cy.location("pathname").should("eq", "/my-exams");
    });
    cy.contains("h2", "Exams").should("not.exist");
  });

  it("gives a user with several roles all of their areas", () => {
    const both = email("multi");
    cy.loginAdmin();
    cy.ensureUser({ email: both, roles: ["proctor", "evaluator", "candidate"] });
    cy.login(both);
    ["/proctor", "/evaluate", "/studio"].forEach((path) => {
      cy.request({ url: path, followRedirect: false }).its("status").should("eq", 200);
    });
    cy.visit("/studio");
    cy.get("#proctoring").should("exist");
    cy.get("#evaluation").should("exist");
    cy.request({ url: "/admin", followRedirect: false }).its("status").should("eq", 302);
  });

  it("applies a role change to a session that is already open", () => {
    const riser = email("riser");
    cy.loginAdmin();
    cy.ensureUser({ email: riser }).then((u) => {
      cy.login(riser);
      cy.request({ url: "/admin", followRedirect: false }).its("status").should("eq", 302);
      cy.getCookies().then((cookies) => {
        // An admin promotes them while they are signed in...
        cy.loginAdmin();
        cy.api("admin.set_user_roles", { user: u.id, roles: ["admin"] });
        // ...and the very same session now opens the admin page.
        cy.clearAllCookies();
        cookies.forEach((c) => cy.setCookie(c.name, c.value, { httpOnly: c.httpOnly, path: c.path }));
        cy.request({ url: "/admin", followRedirect: false }).its("status").should("eq", 200);

        // Demoted again, it is shut out at once.
        cy.loginAdmin();
        cy.api("admin.set_user_roles", { user: u.id, roles: ["candidate"] });
        cy.clearAllCookies();
        cookies.forEach((c) => cy.setCookie(c.name, c.value, { httpOnly: c.httpOnly, path: c.path }));
        cy.request({ url: "/admin", followRedirect: false }).its("status").should("eq", 302);
        cy.api("admin.get_users", {}, { raw: true }).its("status").should("eq", 403);
      });
    });
  });

  it("lets a guest see the public pages only", () => {
    cy.logout();
    cy.request("/open-exams").its("status").should("eq", 200);
    cy.request("/verify-certificate").its("status").should("eq", 200);
    cy.request("/api/ping").its("status").should("eq", 200);
    ["/dashboard", "/studio", "/admin", "/proctor", "/evaluate", "/exam", "/profile", "/exam-analytics", "/analyse"].forEach((path) => {
      cy.request({ url: path, followRedirect: false }).then((res) => {
        expect(res.status, path).to.eq(302);
        expect(res.headers.location, path).to.eq("/login?redirect-to=" + encodeURIComponent(path));
      });
    });
    cy.visit("/open-exams");
    cy.contains("a", "Log in").should("have.attr", "href").and("contain", "/login");
  });
});
