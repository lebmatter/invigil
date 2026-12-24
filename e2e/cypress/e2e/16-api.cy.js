// The REST API: the admin gives a team API access, makes a team token in
// the team's Tokens tab and sees it once; an integration syncs a roster and
// reads results with it; revoking it stops it.
import { email, uid } from "../support/commands";

const teamModal = () => cy.get("#adminTeamModal[open]");
const teamTab = (name) => teamModal().contains('[role="tab"]', name).click();

// api sends one REST request with a token, as an integration does: no
// cookie, no CSRF header.
function api(token, method, path, body) {
  return cy.request({
    method,
    url: "/api/v1" + path,
    body,
    headers: { Authorization: "Bearer " + token },
    failOnStatusCode: false,
  });
}

describe("REST API", () => {
  const team = uid("ApiTeam");
  const sitting = uid("ApiSitting");
  const learner = email("lms");

  before(() => {
    cy.loginAdmin();
    cy.api("admin.save_team", { team_name: team });
    cy.seedCategory(uid("ApiCat"), team);
  });

  it("is granted to a team by the admin", () => {
    cy.loginAdmin();
    cy.visit("/admin/teams");
    cy.get('[data-table="teams"] input[type=search]').type(team);
    cy.get('[data-table="teams"]').contains("tbody tr", team).click();
    const grant = () => teamModal().find('[data-grant="api"]');
    teamTab("API access");
    grant().contains("label", "exams:write").should("not.be.visible");
    grant().contains("label", "API access for this team").find("input").check();
    ["exams:write", "schedules:write", "users:write", "candidates:create", "results:read", "pii:read"].forEach((p) =>
      grant().contains("label", p).find("input").check()
    );
    grant().find("#team-api-ttl").select("365 days");
    teamModal().contains(".dlg-foot button", "Save API access").click();
    cy.toast("API access saved");
    cy.sql("SELECT enabled, max_ttl_days FROM team_grants WHERE team_id = $1 AND channel = 'api'", [team])
      .its("0")
      .should("deep.eq", { enabled: true, max_ttl_days: 365 });
  });

  it("makes a team token, used by an integration until revoked", () => {
    cy.loginAdmin();
    cy.api("admin.set_team_grant", {
      team, channel: "api", enabled: true, max_ttl_days: 365,
      permissions: ["exams:write", "schedules:write", "users:write", "candidates:create", "results:read", "pii:read"],
    });
    cy.visit("/admin/teams");
    cy.get('[data-table="teams"] input[type=search]').type(team);
    cy.get('[data-table="teams"]').contains("tbody tr", team).click();
    teamTab("Tokens");
    teamModal().contains("button", "New team token").click();
    cy.contains("#adminTeamTokenModal[open] h3", team);
    cy.get("#team-token-label").type("Moodle");
    cy.get("#adminTeamTokenModal").contains("label", "candidates:create").find("input").should("be.checked");
    cy.get("#adminTeamTokenModal").contains("label", "evaluations:read").should("not.exist");
    cy.get("#team-token-ttl").select("180 days");
    cy.get("#adminTeamTokenModal").contains("button", "Create token").click();

    cy.contains("#adminTokenMadeModal[open] h3", "The new team token");
    cy.get("#team-token-raw")
      .invoke("val")
      .then((token) => {
        expect(token).to.match(/^inv_tok_/);
        cy.get("#team-token-curl").should("contain.value", "/api/v1/me").and("contain.value", token);
        cy.get("#adminTokenMadeModal").contains("button", "Done").click();
        cy.get('[data-table="tokens"]').contains("tbody tr", "Moodle").should("contain", "Team (API)").and("not.contain", token);

        api(token, "GET", "/me").then((res) => {
          expect(res.status).to.eq(200);
          expect(res.body.data.team).to.eq(team);
        });
        // An exam and a sitting, made by the integration.
        api(token, "POST", "/exams", { title: uid("Api exam"), duration: 20, question_type: "Choices" }).then((res) => {
          expect(res.status).to.eq(201);
          expect(res.body.data.team).to.eq(team);
          api(token, "POST", "/schedules", { name: sitting, exam: res.body.data.name, start_date_time: "2030-01-01T10:00:00Z" })
            .its("status")
            .should("eq", 201);
        });
        // A roster: a new learner gets a candidate account, once.
        const roster = { candidates: [{ email: learner, first_name: "Lena" }, { email: Cypress.expose("adminEmail") }], create_accounts: true };
        api(token, "POST", "/schedules/" + encodeURIComponent(sitting) + "/candidates", roster).then((res) => {
          expect(res.status).to.eq(200);
          expect(res.body.data.counts).to.deep.eq({ created: 1, registered: 0, already: 0, refused: 1 });
        });
        // The new learner signs in themselves: a set-password link by email.
        cy.mailLink(learner, /\/set-password\?token=/).should("contain", "/set-password?token=");
        api(token, "POST", "/schedules/" + encodeURIComponent(sitting) + "/candidates", roster)
          .its("body.data.counts.already")
          .should("eq", 1);
        api(token, "GET", "/schedules/" + encodeURIComponent(sitting) + "/candidates").then((res) => {
          expect(res.body.data.map((c) => c.candidate)).to.deep.eq([learner]);
        });
        api(token, "GET", "/results?limit=5").then((res) => {
          expect(res.status).to.eq(200);
          expect(res.body).to.have.property("next_cursor");
        });
        api(token, "GET", "/categories").its("status").should("eq", 403);

        cy.get('[data-table="tokens"]').contains("tbody tr", "Moodle").click();
        cy.get("#adminInfoModal[open]").contains("button", "Revoke").click();
        cy.confirmDialog("Yes");
        cy.toast("Token revoked");
        api(token, "GET", "/me").its("status").should("eq", 401);
      });
  });

  it("shows the API's calls in the audit log", () => {
    cy.loginAdmin();
    // The roster sync is one change, made by the token.
    cy.visit("/audit?kind=change&channel=api&search=sync_candidates");
    cy.get('[aria-label="Audit log entries"]').contains("tbody tr", "Sync candidates").should("contain", "Moodle").and("contain", "REST API");
    // A refused call is kept as a call.
    cy.visit("/audit?kind=call&channel=api&outcome=denied&search=list_categories");
    cy.get('[aria-label="Audit log entries"]').contains("tbody tr", "List categories").should("contain", "Moodle").click();
    cy.get('dialog[aria-labelledby="auditEntry-title"][open]').contains("dt", "Outcome").next().should("contain", "denied");
  });
});
