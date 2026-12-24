// The audit log page (/audit): the sidebar link, who changed what, an
// entry's changes, filters in the address, the CSV download, and the wall
// around each team and partner.
import { uid, email } from "../support/commands";
import { person } from "../support/ops";

const AUDIT = "[data-audit-table]";
const table = () => cy.get(AUDIT);
const search = () => cy.get(`${AUDIT} input[type=search]`);
const entry = () => cy.get('dialog[aria-labelledby="auditEntry-title"][open]');

// openAudit opens the page from the sidebar and waits for its rows.
function openAudit() {
  cy.visit("/calendar");
  cy.get("aside[data-sidebar]").contains("a", "Audit log").click();
  cy.location("pathname").should("eq", "/audit");
  cy.contains("h1", "Audit log");
  table().find(".dt-foot [role=status]").should("contain", "row");
}

describe("audit log", () => {
  const teamA = uid("AuditA");
  const teamB = uid("AuditB");
  const mgrA = email("auditmgra");
  const mgrB = email("auditmgrb");
  const catA = uid("Audit cat A");
  const catB = uid("Audit cat B");
  const partner = uid("AuditPartner");
  const otherPartner = uid("AuditOther");
  let member;
  let outsider;
  let examTitle;

  before(() => {
    cy.loginAdmin();
    cy.api("admin.save_team", { team_name: teamA });
    cy.api("admin.save_team", { team_name: teamB });
    cy.ensureUser({ email: mgrA, first_name: "Ada", last_name: "Audit" });
    cy.ensureUser({ email: mgrB, first_name: "Bo", last_name: "Audit" });
    cy.api("admin.add_team_manager", { team: teamA, email: mgrA });
    cy.api("admin.add_team_manager", { team: teamB, email: mgrB });
    cy.api("admin.save_partner", { partner_name: partner });
    cy.api("admin.save_partner", { partner_name: otherPartner });
    person("auditpartner").then((p) => {
      member = p;
      cy.api("admin.add_partner_user", { partner, email: p.email });
    });
    person("auditoutsider").then((p) => {
      outsider = p;
      cy.api("admin.add_partner_user", { partner: otherPartner, email: p.email });
    });
    cy.seedExam({ title: uid("Audit partner exam"), partner }).then((exam) => {
      examTitle = exam.title;
    });
    // Each manager makes a category in their team.
    cy.login(mgrA);
    cy.seedCategory(catA, teamA);
    cy.login(mgrB);
    cy.seedCategory(catB, teamB);
  });

  it("shows an admin who changed what, with the fields that changed", () => {
    cy.loginAdmin();
    openAudit();
    search().type(catA);
    cy.location("search").should("contain", "q=");
    table().contains("tbody tr", catA).should("contain", mgrA).and("contain", "Create category").click();
    entry().within(() => {
      cy.contains("dt", "Who").next().should("contain", mgrA);
      cy.contains("dt", "Team").next().should("contain", teamA);
      cy.contains("dt", "Address").should("be.visible");
      cy.contains("td", /^id$/)
        .parent("tr")
        .find("td")
        .then(($td) => expect([...$td].map((el) => el.textContent.trim())).to.deep.eq(["id", "—", catA]));
      cy.contains("button", "Close").click();
    });

    // A record's own history is a link.
    cy.visit("/audit?entity=category&id=" + encodeURIComponent(catA));
    table().find(".dt-bar").should("contain", "Record type").and("contain", "Question categories").and("contain", catA);
    table().find("tbody tr").should("have.length", 1).and("contain", catA);
  });

  it("keeps filters in the address and downloads what is shown", () => {
    cy.loginAdmin();
    cy.visit("/audit?kind=change&entity=category&search=" + encodeURIComponent(catB));
    table().find(".dt-bar").should("contain", "Kind").and("contain", "Changes");
    // The link's filters are kept in the address in the table's own form.
    cy.location("search").should("contain", "f=kind.is.change");
    table().contains("tbody tr", catB);
    cy.get("[data-audit-export]")
      .should("have.attr", "href")
      .and("contain", "/api/audit/export_audit_log?")
      .then((href) => {
        cy.request(href).then((res) => {
          expect(res.headers["content-type"]).to.contain("text/csv");
          expect(res.body).to.contain(catB);
          expect(res.body).not.to.contain(catA);
        });
      });
    cy.dtReset(AUDIT);
    cy.location("search").should("eq", "");
  });

  it("shows a manager their own team only, without addresses", () => {
    cy.login(mgrA);
    openAudit();
    table().should("contain", catA).and("not.contain", catB);
    table().contains("tbody tr", catA).click();
    entry().contains("dt", "Address").should("not.be.visible");
    cy.api("audit.get_audit_log", { search: catB }).its("rows").should("have.length", 0);
  });

  it("shows a partner's member their partner only", () => {
    cy.login(member.email);
    openAudit();
    table().should("contain", examTitle).and("not.contain", catA);
    cy.login(outsider.email);
    openAudit();
    table().should("not.contain", examTitle);
  });

  it("is not for candidates", () => {
    const cand = email("auditcand");
    cy.loginAdmin();
    cy.ensureUser({ email: cand });
    cy.login(cand);
    cy.visit("/my-exams");
    cy.contains("h1", "My exams");
    cy.get('a[href="/audit"]').should("not.exist");
    cy.request({ url: "/audit", failOnStatusCode: false }).its("body").should("not.contain", "auditApp");
  });
});
