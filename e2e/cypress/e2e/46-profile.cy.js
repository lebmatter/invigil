// The profile page: changing one's name and password.
import { email, PASSWORD } from "../support/commands";

// person creates a user for one test. Password changes are rate limited
// per user, and a changed password would break a cached session.
function person(first, last) {
  cy.loginAdmin();
  const who = email("profile");
  cy.ensureUser({ email: who, first_name: first, last_name: last });
  cy.login(who);
  return who;
}

// signIn fills in the login form.
function signIn(who, password) {
  cy.visit("/login");
  cy.get("#email").type(who);
  cy.get("#password").type(password);
  cy.get("#loginForm button[type=submit]").click();
}

describe("profile", () => {
  it("shows the account and saves a new name", () => {
    const who = person("Lata", "Before");
    cy.visit("/profile");
    cy.contains(".profile-head h1", "Lata Before");
    cy.contains(".profile-head p", who);
    cy.get("#first_name").should("have.value", "Lata");
    cy.get("#last_name").should("have.value", "Before");

    cy.get("#first_name").clear().type("Latha");
    cy.get("#last_name").clear().type("After");
    cy.contains("#profileForm button", "Save").click();
    cy.toast("Profile saved");
    // The name at the top follows without a reload.
    cy.contains(".profile-head h1", "Latha After");

    cy.sql("SELECT first_name, last_name, full_name FROM users WHERE email = $1", [who])
      .its("0")
      .should("deep.eq", { first_name: "Latha", last_name: "After", full_name: "Latha After" });
    cy.reload();
    cy.get("#first_name").should("have.value", "Latha");
    cy.get("#last_name").should("have.value", "After");
  });

  it("fits a small phone, with the header's links on one line", () => {
    cy.viewport(360, 740);
    person("Small", "Screen");
    cy.visit("/profile");
    cy.contains(".profile-head h1", "Small Screen");
    cy.get(".site-nav a").should(($a) => {
      expect($a.length).to.equal(2);
      expect($a[0].getBoundingClientRect().height, "one line").to.be.lessThan(45);
      const d = $a[0].ownerDocument.documentElement;
      expect(d.scrollWidth, "nothing wider than the screen").to.be.at.most(d.clientWidth);
    });
  });

  it("refuses an empty first name", () => {
    const who = person("Keep", "Me");
    cy.visit("/profile");
    cy.get("#first_name").clear();
    cy.contains("#profileForm button", "Save").click();
    cy.uiDialog().should("contain", "First name is required");
    cy.sql("SELECT first_name FROM users WHERE email = $1", [who]).its("0.first_name").should("eq", "Keep");
  });

  it("changes the password: the new one signs in, the old one does not", () => {
    const who = person("Pass", "Word");
    const fresh = "a-new-password-2";
    cy.visit("/profile");
    cy.contains(".profile-row h2", "Password");
    cy.get("#current_password").type(PASSWORD);
    cy.get("#new_password").type(fresh);
    cy.contains("#passwordForm button", "Change password").click();
    cy.toast("Password changed");
    // The form is cleared and this browser stays signed in.
    cy.get("#current_password").should("have.value", "");
    cy.get("#new_password").should("have.value", "");
    cy.visit("/profile");
    cy.contains(".profile-head p", who);

    cy.logout();
    signIn(who, PASSWORD);
    cy.get("#loginForm [role=alert]").should("be.visible").and("not.be.empty");
    cy.location("pathname").should("eq", "/login");

    signIn(who, fresh);
    cy.location("pathname").should("eq", "/my-exams");
    cy.contains(who);
  });

  it("refuses a wrong current password and a short new one", () => {
    const who = person("Wrong", "Guess");
    cy.sql("SELECT password_hash FROM users WHERE email = $1", [who]).then((before) => {
      cy.visit("/profile");
      cy.get("#current_password").type("not-my-password");
      cy.get("#new_password").type("a-new-password-3");
      cy.contains("#passwordForm button", "Change password").click();
      cy.uiDialog().should("contain", "Current password is incorrect");

      cy.reload();
      cy.get("#current_password").type(PASSWORD);
      cy.get("#new_password").type("short");
      cy.contains("#passwordForm button", "Change password").click();
      cy.uiDialog().should("contain", "Password must be at least 8 characters");

      cy.sql("SELECT password_hash FROM users WHERE email = $1", [who]).should("deep.eq", before);
    });
  });

  it("is for signed-in users only", () => {
    cy.logout();
    cy.request({ url: "/profile", followRedirect: false }).then((res) => {
      expect(res.status).to.eq(302);
      expect(res.headers.location).to.eq("/login?redirect-to=%2Fprofile");
    });
  });
});
