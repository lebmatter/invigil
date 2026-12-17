// Signing in and out, and the password links.
import { email, PASSWORD } from "../support/commands";

describe("login", () => {
  const user = email("login");

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: user, first_name: "Lina", last_name: "Login" });
  });

  beforeEach(() => {
    cy.logout();
  });

  it("sends a guest to the login page and back to where they were going", () => {
    cy.visit("/profile");
    cy.location("pathname").should("eq", "/login");
    cy.location("search").should("contain", "redirect-to=%2Fprofile");

    cy.get("#email").type(user);
    cy.get("#password").type(PASSWORD);
    cy.get("#loginForm").contains("button", "Login").click();

    cy.location("pathname").should("eq", "/profile");
    cy.contains(".result-card-subtitle", user);
  });

  it("lands on the dashboard after a plain login", () => {
    cy.visit("/login");
    cy.get("#email").type(user);
    cy.get("#password").type(PASSWORD + "{enter}");
    cy.location("pathname").should("eq", "/dashboard");
    cy.get(".user-email").should("have.text", user);

    // Someone signed in has no use for the login page.
    cy.visit("/login");
    cy.location("pathname").should("eq", "/dashboard");
  });

  it("refuses a wrong password without saying which part was wrong", () => {
    cy.visit("/login");
    cy.get("#email").type(user);
    cy.get("#password").type("not-the-password{enter}");
    cy.get("#loginForm [role=alert]").should("be.visible").invoke("text").as("wrongPassword");
    cy.location("pathname").should("eq", "/login");

    cy.get("#email").clear().type(email("nobody"));
    cy.get("#password").clear().type("not-the-password{enter}");
    cy.get("#loginForm [role=alert]").should("be.visible").invoke("text").then(function (unknownUser) {
      expect(unknownUser).to.eq(this.wrongPassword);
    });

    cy.request({ url: "/dashboard", followRedirect: false }).its("status").should("eq", 302);
  });

  it("does not follow a redirect to another site", () => {
    cy.visit("/login?redirect-to=//evil.example/x");
    cy.get("#email").type(user);
    cy.get("#password").type(PASSWORD + "{enter}");
    cy.location("pathname").should("eq", "/dashboard");
  });

  it("logs out from the account menu", () => {
    cy.visit("/login");
    cy.get("#email").type(user);
    cy.get("#password").type(PASSWORD + "{enter}");
    cy.location("pathname").should("eq", "/dashboard");

    cy.get(".user-button").click();
    cy.get("#user-menu").contains("Log out").click();
    cy.location("pathname").should("eq", "/login");

    cy.visit("/dashboard");
    cy.location("pathname").should("eq", "/login");
  });

  it("keeps a disabled account out", () => {
    const off = email("disabled");
    cy.loginAdmin();
    cy.ensureUser({ email: off }).then((u) => cy.api("admin.set_user_enabled", { user: u.id, enabled: 0 }));
    cy.logout();

    cy.visit("/login");
    cy.get("#email").type(off);
    cy.get("#password").type(PASSWORD + "{enter}");
    cy.get("#loginForm [role=alert]").should("be.visible");
    cy.location("pathname").should("eq", "/login");
  });
});

describe("the API's guards", () => {
  it("answers 401 to a guest and refuses a call without the CSRF token", () => {
    cy.logout();
    cy.api("auth.update_profile", { first_name: "X" }, { raw: true }).then((res) => {
      expect(res.status).to.eq(401);
      expect(res.body.message).to.eq("You must be logged in");
    });

    cy.loginAdmin();
    cy.request({ method: "POST", url: "/api/auth/update_profile", body: { first_name: "X" }, failOnStatusCode: false }).then((res) => {
      expect(res.status).to.be.oneOf([400, 403]);
    });
    cy.request({
      method: "POST",
      url: "/api/auth/update_profile",
      body: { first_name: "X" },
      headers: { "X-CSRF-Token": "forged" },
      failOnStatusCode: false,
    }).then((res) => {
      expect(res.status).to.eq(403);
      expect(res.body.message).to.contain("session has expired");
    });
  });

  it("shows an error page for an address that does not exist", () => {
    cy.loginAdmin();
    cy.visit("/no-such-page", { failOnStatusCode: false });
    cy.contains("The page you are looking for does not exist");
    cy.contains("a", "Go to dashboard").should("have.attr", "href", "/dashboard");
  });
});

describe("password links", () => {
  beforeEach(() => {
    cy.logout();
  });

  it("emails a reset link that sets a new password and signs the user in", () => {
    const user = email("forgot");
    const newPassword = "a-brand-new-password";
    cy.loginAdmin();
    cy.ensureUser({ email: user });
    cy.logout();

    cy.visit("/login");
    cy.contains("a", "Forgot password?").click();
    cy.location("pathname").should("eq", "/forgot-password");
    cy.get("#email").type(user);
    cy.contains("button", "Send link").click();
    cy.contains("If an account exists for that email, a link has been sent.").should("be.visible");
    cy.get("#forgotForm").should("not.be.visible");

    cy.mailLink(user, /set-password\?token=/).then((link) => {
      cy.visit(link);
      cy.contains(".result-card-subtitle", `Choose a password for ${user}.`);

      // The two entries must match, and the password must be long enough.
      cy.get("#password").type(newPassword);
      cy.get("#confirm").type("something-else{enter}");
      cy.get("#setForm [role=alert]").should("have.text", "The passwords do not match");

      cy.get("#password").clear().type("short");
      cy.get("#confirm").clear().type("short{enter}");
      cy.get("#setForm [role=alert]").should("contain", "at least 8 characters");

      cy.get("#password").clear().type(newPassword);
      cy.get("#confirm").clear().type(newPassword);
      cy.contains("button", "Save password").click();
      cy.location("pathname").should("eq", "/dashboard");
      cy.get(".user-email").should("have.text", user);

      // The link works once.
      cy.logout();
      cy.visit(link);
      cy.contains("This link is invalid or has expired.");
      cy.contains("a", "Request a new link").should("have.attr", "href", "/forgot-password");
    });

    // The old password is gone; the new one works.
    cy.api("auth.login", { email: user, password: PASSWORD }, { raw: true }).its("status").should("be.gte", 400);
    cy.api("auth.login", { email: user, password: newPassword }, { raw: true }).its("status").should("eq", 200);
  });

  it("gives the same answer for an unknown address and sends nothing", () => {
    const ghost = email("ghost");
    cy.visit("/forgot-password");
    cy.get("#email").type(ghost + "{enter}");
    cy.contains("If an account exists for that email, a link has been sent.").should("be.visible");
    cy.mail(ghost).should("have.length", 0);
  });

  it("rejects a made-up token", () => {
    cy.visit("/set-password?token=not-a-real-token");
    cy.contains("This link is invalid or has expired.");
    cy.get("#setForm").should("not.exist");
    cy.api("auth.set_password", { token: "not-a-real-token", password: "long-enough-password" }, { raw: true }).then((res) => {
      expect(res.status).to.eq(400);
      expect(res.body.message).to.eq("This link is invalid or has expired");
    });
  });

  it("ends the other sessions of a user whose password is reset", () => {
    const user = email("sessions");
    cy.loginAdmin();
    cy.ensureUser({ email: user });
    cy.logout();

    // A session on "another device".
    cy.api("auth.login", { email: user, password: PASSWORD });
    cy.getCookies().then((cookies) => {
      const restore = () => cookies.forEach((c) => cy.setCookie(c.name, c.value, { httpOnly: c.httpOnly, path: c.path }));
      // Those cookies are a working session until the password changes.
      cy.logout();
      restore();
      cy.request({ url: "/dashboard", followRedirect: false }).its("status").should("eq", 200);

      cy.logout();
      cy.api("auth.forgot_password", { email: user });
      cy.mailLink(user, /set-password\?token=/).then((link) => {
        const token = new URL(link).searchParams.get("token");
        cy.api("auth.set_password", { token, password: "another-new-password" });
      });
      // Back on the first device: its session no longer signs in.
      cy.logout();
      restore();
      cy.request({ url: "/dashboard", followRedirect: false }).its("status").should("eq", 302);
    });
  });
});
