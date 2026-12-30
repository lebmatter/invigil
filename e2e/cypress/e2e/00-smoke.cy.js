// The harness itself: the server answers, the admin can sign in, and the
// control API works. If this fails, nothing else will pass.
import { email } from "../support/commands";

describe("harness", () => {
  it("serves the site", () => {
    cy.request("/api/ping").its("body.message").should("eq", "pong");
    cy.visit("/login");
    cy.contains(".auth-card h1", "Log in");
  });

  it("signs the admin in and reaches the control API", () => {
    cy.loginAdmin();
    cy.visit("/dashboard");
    cy.location("pathname").should("eq", "/studio");
    cy.get("#site-more").contains("a", "Users");

    const who = email("smoke");
    cy.ensureUser({ email: who, first_name: "Smoke", last_name: "Test" }).its("email").should("eq", who);
    cy.sql("SELECT email FROM users WHERE email = $1", [who]).should("have.length", 1);
    cy.mail(who).should("have.length", 0);

    cy.login(who);
    cy.visit("/dashboard");
    cy.location("pathname").should("eq", "/my-exams");
    cy.contains(who);
  });
});
