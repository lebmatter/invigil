// The data table (static/js/datatable.js) on a list loaded whole, where every
// filter works: choices with their counts, text, one end of a range, match
// any, the address and Back, the keyboard, and a phone's screen.
import { uid } from "../support/commands";

const PARTNERS = '[data-table="partners"]';
const table = () => cy.get(PARTNERS);
const rows = () => table().find("tbody tr.dt-row");
const pop = () => cy.get(".dt-pop:visible");

describe("data table", () => {
  const tag = uid("Dt");
  const name = (x) => `${tag}-${x}`;

  before(() => {
    cy.loginAdmin();
    cy.api("admin.save_partner", { partner_name: name("A"), description: "first", is_active: 1 });
    cy.api("admin.save_partner", { partner_name: name("B"), description: "second", is_active: 0 });
    cy.api("admin.save_partner", { partner_name: name("C"), description: "third", is_active: 1 });
  });

  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/admin/partners");
    table().find("input[type=search]").type(tag);
    rows().should("have.length", 3);
  });

  it("filters by choices, text and a range, all or any, and keeps the view in the address", () => {
    // A choice shows how many rows have it, given the search.
    table().find('.dt-bar [data-a=new][data-col="status"]').click();
    pop().contains("label.item", "Active").find("small").should("have.text", "2");
    pop().contains("label.item", "Inactive").find("small").should("have.text", "1");
    pop().contains("label.item", "Inactive").find("input").check();
    pop().then(($p) => $p[0].hidePopover());
    rows().should("have.length", 1).and("contain", name("B"));
    cy.location("search").should("contain", "f=status.in.Inactive");

    // A second filter: all of them must hold, or, switched, any.
    cy.dtFilter(PARTNERS, "name", null, { op: "contains", values: ["-A"] });
    table().contains("td.none", "No partners match.");
    table().find(".dt-bar").contains("label", "Match any").find("input").check();
    rows().should("have.length", 2).and("contain", name("A")).and("contain", name("B"));
    cy.location("search").should("contain", "any=1");

    // A reload keeps it all; Back undoes the last step.
    cy.reload();
    rows().should("have.length", 2);
    table().find("input[type=search]").should("have.value", tag);
    cy.go("back");
    table().contains("td.none", "No partners match.");
    table().find(".dt-bar").contains("label", "Match any").find("input").should("not.be.checked");

    // One end of a range is enough; no partner here has members.
    cy.dtReset(PARTNERS);
    table().find("input[type=search]").type(tag);
    cy.dtFilter(PARTNERS, "members", null, { op: "between", values: ["1", ""] });
    table().find(".dt-bar").should("contain", "Members").and("contain", "from 1");
    table().contains("td.none", "No partners match.");
    cy.dtFilter(PARTNERS, "members", null, { op: "lte", values: ["0"] });
    rows().should("have.length", 3);

    // "does not contain" leaves out the rows that do.
    cy.dtUnfilter(PARTNERS, "members");
    cy.dtFilter(PARTNERS, "description", null, { op: "excludes", values: ["second"] });
    rows().should("have.length", 2).and("not.contain", name("B"));
  });

  it("sorts and hides from a column's menu, and opens a row from the keyboard", () => {
    cy.dtSort(PARTNERS, "Partner", "desc");
    rows().first().should("contain", name("C"));
    table().contains("thead th button", "Description").click();
    pop().contains("[role=menuitem]", "Hide column").click();
    table().find("thead").should("not.contain", "Description");

    // Enter on a row opens its page; its first cell links there as well.
    rows().first().find("a.dt-open").should("have.attr", "href", `/admin/partners/${encodeURIComponent(name("C"))}`);
    rows().first().focus().type("{enter}");
    cy.location("pathname").should("eq", `/admin/partners/${encodeURIComponent(name("C"))}`);
    cy.get("#partner-page").contains("h1", name("C"));
  });

  it("lays rows out as cards on a phone", () => {
    cy.viewport(390, 844);
    table().find("thead").should("not.be.visible");
    rows().first().find("td").first().should("have.attr", "data-l", "Partner");
    rows().first().should("have.css", "display", "block");
    // The table, its toolbar and its pages fit the screen.
    table().should(($t) => {
      expect($t[0].getBoundingClientRect().right).to.be.at.most(390);
      expect($t[0].scrollWidth).to.be.at.most($t[0].clientWidth + 1);
    });
  });
});
