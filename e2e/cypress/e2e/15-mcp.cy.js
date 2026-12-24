// MCP access: the admin gives a team MCP access, a manager of the team makes
// an API token on their profile, an agent uses it at /mcp, and revoking it
// stops it. The admin sees the team's tokens, and their calls in the audit log.
import { email, uid } from "../support/commands";

const modal = () => cy.get("#adminTeamModal[open]");
const teamTab = (name) => modal().contains('[role="tab"]', name).click();

// mcp posts one JSON-RPC message to /mcp with a token, as an agent does:
// no cookie, no CSRF header.
function mcp(token, body) {
  return cy.request({
    method: "POST",
    url: "/mcp",
    body: Object.assign({ jsonrpc: "2.0", id: 1 }, body),
    headers: { Authorization: "Bearer " + token, "Content-Type": "application/json" },
    failOnStatusCode: false,
  });
}

describe("MCP access", () => {
  const team = uid("McpTeam");
  const who = email("mcpmgr");

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: who, first_name: "Mia", last_name: "Agent" });
    cy.api("admin.save_team", { team_name: team });
    cy.api("admin.add_team_manager", { team, email: who });
    cy.seedCategory(uid("McpCat"), team);
  });

  it("is granted to a team by the admin", () => {
    cy.loginAdmin();
    cy.visit("/admin/teams");
    cy.get('[data-table="teams"] input[type=search]').type(team);
    cy.get('[data-table="teams"]').contains("tbody tr", team).click();
    const mcp = () => modal().find('[data-grant="mcp"]');
    teamTab("MCP access");
    mcp().contains("label", "MCP access for this team").find("input").check();
    mcp().contains("label", "questions:read").find("input").check();
    mcp().contains("label", "exams:read").find("input").check();
    mcp().find("#team-mcp-ttl").select("7 days");
    modal().contains(".dlg-foot button", "Save MCP access").click();
    cy.toast("MCP access saved");
    cy.sql("SELECT permissions, enabled, max_ttl_days FROM team_grants WHERE team_id = $1 AND channel = 'mcp'", [team])
      .its("0")
      .should((g) => {
        expect(g.enabled).to.eq(true);
        expect(g.max_ttl_days).to.eq(7);
        expect(g.permissions).to.match(/questions:read/).and.match(/exams:read/);
      });
  });

  it("lets a manager make a token, used by an agent until revoked", () => {
    cy.loginAdmin();
    cy.api("admin.set_team_grant", { team, channel: "mcp", enabled: true, permissions: ["questions:read", "exams:read"], max_ttl_days: 7 });
    cy.login(who);
    cy.visit("/profile");
    cy.contains("#api-tokens h2", "API tokens");
    cy.contains("#api-tokens", "You have no tokens.");
    cy.contains("#api-tokens button", "New token").click();

    cy.get("#token-label").type("Claude in CI");
    cy.get("#token-team").select(team);
    // The grant's permissions are offered, ticked; nothing beyond it.
    cy.contains("label", "questions:read").find("input").should("be.checked");
    cy.contains("label", "exams:read").find("input").uncheck();
    cy.get("dialog[open]").contains("label", "questions:write").should("not.exist");
    cy.get("#token-ttl option").should("have.length", 1);
    cy.contains("button", "Create token").click();

    cy.contains("dialog[open] h3", "Your new token");
    cy.get("#token-raw")
      .invoke("val")
      .then((token) => {
        expect(token).to.match(/^inv_pat_/);
        cy.get("#token-claude").should("contain.value", "claude mcp add --transport http invigil").and("contain.value", token);
        cy.contains("dialog[open] button", "Done").click();
        cy.contains("#api-tokens .item-title", "Claude in CI").should("contain", token.slice(-4));
        // Shown once: the page keeps only its last characters.
        cy.get("#api-tokens").should("not.contain", token);

        mcp(token, { method: "tools/list" }).then((res) => {
          expect(res.status).to.eq(200);
          const names = res.body.result.tools.map((t) => t.name);
          expect(names).to.include("list_categories");
          expect(names).not.to.include("list_exams");
        });
        mcp(token, { method: "tools/call", params: { name: "list_categories", arguments: {} } }).then((res) => {
          expect(res.body.result.isError).to.eq(false);
          expect(res.body.result.content[0].text).to.contain("McpCat");
        });

        cy.contains("#api-tokens button", "Revoke").click();
        cy.confirmDialog("Yes");
        cy.toast("Token revoked");
        cy.contains("#api-tokens", "You have no tokens.");
        mcp(token, { method: "ping" }).its("status").should("eq", 401);
      });
  });

  it("shows the admin the team's tokens and the audit log", () => {
    cy.loginAdmin();
    cy.visit("/admin/teams");
    cy.get('[data-table="teams"] input[type=search]').type(team);
    cy.get('[data-table="teams"]').contains("tbody tr", team).click();
    teamTab("Tokens");
    // No API access: the team cannot have a token of its own.
    modal().contains("button", "New team token").should("be.disabled");
    cy.dtFilter('[data-table="tokens"]', "status", "Any, with revoked and expired");
    cy.get('[data-table="tokens"]').contains("tbody tr", "Claude in CI").should("contain", "Revoked");
    cy.visit("/audit?kind=call&channel=mcp&outcome=ok&search=list_categories");
    cy.get('[aria-label="Audit log entries"]').contains("tbody tr", "List categories").should("contain", who).and("contain", "Claude in CI").and("contain", "MCP");
  });
});
