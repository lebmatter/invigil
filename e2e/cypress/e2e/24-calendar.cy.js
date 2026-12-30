// The Calendar page: the list of every schedule, the month grid, moving
// between months, and what a manager's calendar leaves out.
import { uid, email, iso } from "../support/commands";
import { exactly, localStamp, seedStudioExam, seedCandidate, seedTeam, openStudio, panel } from "../support/studio";

// openCalendar opens the calendar page and waits for it to be drawn.
function openCalendar() {
  cy.visit("/calendar");
  cy.contains("h1", "Calendar");
  cy.get("section.view:visible .cal-nav").should("be.visible");
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

const month = () => cy.get('section.view:visible select[aria-label="Month"]');
const year = () => cy.get('section.view:visible select[aria-label="Year"]');
const listRow = (examTitle) => panel("Schedules").contains(".item .item-title", exactly(examTitle)).closest(".item");
// The days of the month on show, without the neighbours' that fill the grid.
const thisMonth = "section.view:visible .cal-day:not(.cal-day-other)";
// The cell of a day of the month on show.
const dayCell = (n) =>
  cy
    .get(thisMonth)
    .filter((_, el) => el.querySelector(".cal-day-num").textContent.trim() === String(n));
const eventOf = (examTitle) => `.cal-event[title^="${examTitle}"]`;
const allSchedules = () => cy.api("studio.get_all_schedules");
// A schedule's start as the server writes it, read as the page reads it.
const startOf = (name) =>
  allSchedules().then((list) => new Date(list.find((s) => s.name === name).start_date_time.replace(" ", "T")));

function shouldShowMonth(d) {
  month().find("option:selected").should("have.text", MONTHS[d.getMonth()]);
  year().find("option:selected").should("have.text", String(d.getFullYear()));
}

// The tenth of next month, at ten.
function nextMonthTenth() {
  const now = new Date();
  return new Date(now.getFullYear(), now.getMonth() + 1, 10, 10, 0, 0, 0);
}

describe("calendar, as an admin", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("opens on this month, with today marked", () => {
    const today = new Date();
    openCalendar();
    shouldShowMonth(today);

    // Monday to Sunday, six weeks.
    cy.get("section.view:visible .cal-day-header").then(($h) => {
      expect([...$h].map((el) => el.textContent)).to.deep.eq(["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]);
    });
    cy.get("section.view:visible .cal-day").should("have.length", 42);
    const daysInMonth = new Date(today.getFullYear(), today.getMonth() + 1, 0).getDate();
    cy.get(thisMonth).should("have.length", daysInMonth);
    cy.get("section.view:visible .cal-day-today").should("have.length", 1).find(".cal-day-num").should("have.text", String(today.getDate()));

    // The years on offer run from five back to two ahead.
    year()
      .find("option")
      .then(($o) => [...$o].map((o) => Number(o.textContent)))
      .should("deep.eq", Array.from({ length: 8 }, (_, i) => today.getFullYear() - 5 + i));
  });

  it("moves between months with the arrows and the pickers", () => {
    openCalendar();
    const now = new Date();
    const at = (offset) => new Date(now.getFullYear(), now.getMonth() + offset, 1);
    const prev = () => cy.get('section.view:visible button[aria-label="Previous month"]');
    const next = () => cy.get('section.view:visible button[aria-label="Next month"]');

    next().click();
    shouldShowMonth(at(1));
    // Today is none of next month's own days. Near a month's end it can be
    // among the days shown before them, from this month, and marked there.
    cy.get("section.view:visible .cal-day-today:not(.cal-day-other)").should("not.exist");
    prev().click();
    shouldShowMonth(at(0));
    cy.get("section.view:visible .cal-day-today").should("have.length", 1);
    prev().click();
    shouldShowMonth(at(-1));

    // The arrows carry over the turn of the year, both ways.
    month().select("December");
    year().select(String(now.getFullYear() - 1));
    shouldShowMonth(new Date(now.getFullYear() - 1, 11, 1));
    next().click();
    shouldShowMonth(new Date(now.getFullYear(), 0, 1));
    prev().click();
    shouldShowMonth(new Date(now.getFullYear() - 1, 11, 1));

    // A picked month is drawn: February of a leap year has 29 days.
    const leap = [...Array(8)].map((_, i) => now.getFullYear() - 5 + i).find((y) => y % 4 === 0 && (y % 100 !== 0 || y % 400 === 0));
    month().select("February");
    year().select(String(leap));
    cy.get(thisMonth).should("have.length", 29);
    // The first of the month sits under its weekday (Monday first).
    const firstColumn = (new Date(leap, 1, 1).getDay() + 6) % 7;
    cy.get("section.view:visible .cal-day").eq(firstColumn).should("not.have.class", "cal-day-other").find(".cal-day-num").should("have.text", "1");
    if (firstColumn > 0) {
      cy.get("section.view:visible .cal-day").eq(firstColumn - 1).should("have.class", "cal-day-other");
    }
  });

  it("lists every schedule with its exam, status, type, badge and candidates", () => {
    const running = seedStudioExam();
    const coming = seedStudioExam();
    const done = seedStudioExam();
    const runningName = uid("Running");
    const comingName = uid("Coming");
    const doneName = uid("Done");
    const who = seedCandidate();
    cy.seedSchedule(running.name, { schedule_name: runningName, badge: "LIVE" });
    cy.addCandidates(runningName, [who.email]);
    cy.seedSchedule(coming.name, {
      schedule_name: comingName,
      start_date_time: localStamp(nextMonthTenth()),
      schedule_type: "Flexible",
      schedule_expire_in_days: 2,
    });
    cy.seedSchedule(done.name, { schedule_name: doneName });
    cy.shiftSchedule(doneName, -3 * 24 * 60);

    openCalendar();
    listRow(running.title).scrollIntoView();
    listRow(running.title).within(() => {
      cy.contains(".badge", "Ongoing").should("have.attr", "data-variant", "success");
      cy.contains("span", "Fixed");
      cy.contains(".badge", "LIVE").should("be.visible");
      cy.contains("span", "1 candidates").should("be.visible");
      cy.contains("a", "Analyse").should("not.be.visible");
    });
    listRow(coming.title).scrollIntoView();
    listRow(coming.title).within(() => {
      cy.contains(".badge", "Upcoming").should("have.attr", "data-variant", "info");
      cy.contains("span", "Flexible");
      cy.contains(".item-meta > span", "candidates").should("not.be.visible");
    });
    // A completed schedule is dimmed and links to its analytics.
    listRow(done.title).scrollIntoView();
    listRow(done.title)
      .should("have.class", "dim")
      .within(() => {
        cy.contains(".badge", "Completed").should("have.attr", "data-variant", "secondary");
        cy.contains("a", "Analyse")
          .should("be.visible")
          .and("have.attr", "href", `/analyse?exam=${encodeURIComponent(done.name)}&schedule=${encodeURIComponent(doneName)}`);
      });
    listRow(running.title).should("not.have.class", "dim");

    // Open schedules come first, soonest on top; completed ones follow.
    panel("Schedules")
      .find(".item .item-title")
      .then(($t) => {
        const titles = [...$t].map((el) => el.textContent.trim());
        const mine = titles.filter((t) => [running.title, coming.title, done.title].includes(t));
        expect(mine).to.deep.eq([running.title, coming.title, done.title]);
      });

    // The count is of all schedules the admin can see.
    allSchedules().then((list) => {
      panel("Schedules").find("h2 .count").should("have.text", String(list.length));
      panel("Schedules").find(".item").should("have.length", list.length);
    });
  });

  it("draws a running schedule on its day, under its badge", () => {
    const exam = seedStudioExam();
    const name = uid("Today");
    cy.seedSchedule(exam.name, { schedule_name: name, badge: "TODAY" });

    startOf(name).then((start) => {
      openCalendar();
      listRow(exam.title).scrollIntoView();
      listRow(exam.title).click();
      shouldShowMonth(start);
      dayCell(start.getDate())
        .find(eventOf(exam.title))
        .should("have.length", 1)
        .and("have.text", "TODAY")
        .and("have.attr", "title", `${exam.title} · TODAY`)
        .and("not.have.class", "cal-event-completed");
      // It is drawn once: on no other day of the month.
      cy.get(`${thisMonth} ${eventOf(exam.title)}`).should("have.length", 1);
    });
  });

  it("jumps to a schedule's month and draws a flexible schedule across its days", () => {
    const exam = seedStudioExam();
    const name = uid("Window");
    const start = nextMonthTenth();
    // No badge: the exam's title is the label.
    cy.seedSchedule(exam.name, {
      schedule_name: name,
      start_date_time: localStamp(start),
      schedule_type: "Flexible",
      schedule_expire_in_days: 2,
      badge: "",
    });

    openCalendar();
    shouldShowMonth(new Date());
    // (The six weeks on show may reach into next month; its days are apart.)
    cy.get(`${thisMonth} ${eventOf(exam.title)}`).should("not.exist");

    listRow(exam.title).scrollIntoView();
    listRow(exam.title).find(".item-sub").should("contain", String(start.getFullYear()));
    listRow(exam.title).click();
    shouldShowMonth(start);

    // Open for two days after the tenth: three cells, first to last.
    dayCell(10).find(eventOf(exam.title)).should("have.class", "cal-event-start").and("have.text", exam.title);
    dayCell(11).find(eventOf(exam.title)).should("have.class", "cal-event-middle");
    dayCell(12).find(eventOf(exam.title)).should("have.class", "cal-event-end");
    dayCell(9).find(eventOf(exam.title)).should("not.exist");
    dayCell(13).find(eventOf(exam.title)).should("not.exist");
    dayCell(10).find(eventOf(exam.title)).should("have.attr", "title", exam.title);

    // Back on this month it is gone again.
    cy.get('section.view:visible button[aria-label="Previous month"]').click();
    shouldShowMonth(new Date());
    cy.get(`${thisMonth} ${eventOf(exam.title)}`).should("not.exist");
  });

  it("greys out a completed schedule on the grid", () => {
    const exam = seedStudioExam();
    const name = uid("Past");
    cy.seedSchedule(exam.name, { schedule_name: name, badge: "PAST" });
    cy.shiftSchedule(name, -3 * 24 * 60);

    startOf(name).then((start) => {
      openCalendar();
      listRow(exam.title).scrollIntoView();
      listRow(exam.title).click();
      shouldShowMonth(start);
      dayCell(start.getDate())
        .find(eventOf(exam.title))
        .should("have.class", "cal-event-completed")
        .and("have.class", "cal-event-single")
        .and("have.text", "PAST");
    });
  });

  it("gives the schedules of one exam one colour", () => {
    const exam = seedStudioExam();
    const other = seedStudioExam();
    const first = nextMonthTenth();
    const second = new Date(first.getFullYear(), first.getMonth(), 15, 10, 0, 0, 0);
    cy.seedSchedule(exam.name, { start_date_time: localStamp(first), badge: "ONE" });
    cy.seedSchedule(exam.name, { start_date_time: localStamp(second), badge: "TWO" });
    cy.seedSchedule(other.name, { start_date_time: localStamp(second), badge: "OTHER" });

    openCalendar();
    cy.get('section.view:visible button[aria-label="Next month"]').click();
    shouldShowMonth(first);
    const colour = ($el) => [...$el[0].classList].find((c) => /^cal-color-\d$/.test(c));
    dayCell(10)
      .find(eventOf(exam.title))
      .should("have.text", "ONE")
      .then(($one) => {
        expect(colour($one)).to.match(/^cal-color-[0-7]$/);
        dayCell(15).find(`.cal-event[title="${exam.title} · TWO"]`).should("have.class", colour($one));
        // The dot in the list is the same colour.
        panel("Schedules").contains(".item .item-title", exactly(exam.title)).closest(".item").find(".cal-dot").should("have.class", colour($one));
      });
    // Two schedules on one day are both drawn.
    dayCell(15).find(".cal-event").filter(`[title^="${exam.title}"], [title^="${other.title}"]`).should("have.length", 2);
  });

  it("is reached from the sidebar, below the studio and the live monitor", () => {
    const exam = seedStudioExam();
    cy.seedSchedule(exam.name, { start_date_time: iso(600) });
    openStudio("exams");
    cy.get('.studio-tabs a[data-section="calendar"]').should("not.exist");
    cy.get("aside[data-sidebar] a[href='/studio']").parent().nextAll().find("a").then(($a) => {
      expect([...$a].slice(0, 3).map((a) => a.getAttribute("href"))).to.deep.eq(["/monitor", "/calendar", "/analyse"]);
    });
    cy.get("aside[data-sidebar] a[href='/calendar']").click();
    cy.location("pathname").should("eq", "/calendar");
    cy.get("aside[data-sidebar] a[href='/calendar']").should("have.attr", "aria-current", "page");
    cy.get("aside[data-sidebar] a[href='/studio']").should("not.have.attr", "aria-current");
    listRow(exam.title).should("exist");
  });

  it("is still found at its old address in the studio", () => {
    cy.visit("/studio/calendar");
    cy.location("pathname").should("eq", "/calendar");
  });
});

describe("calendar, as a manager", () => {
  const manager = email("mgr");
  let team;
  let otherTeam;

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Calendar", last_name: "Manager", roles: ["manager"] });
    cy.then(() => {
      team = seedTeam(manager);
      otherTeam = seedTeam();
    });
  });

  it("shows the team's schedules and those of no team, not another team's", () => {
    cy.loginAdmin();
    const mine = seedStudioExam({ team });
    const open = seedStudioExam();
    const theirs = seedStudioExam({ team: otherTeam });
    const at = nextMonthTenth();
    [mine, open, theirs].forEach((exam) => cy.seedSchedule(exam.name, { start_date_time: localStamp(at) }));

    cy.login(manager);
    openCalendar();
    listRow(mine.title).should("exist");
    listRow(open.title).should("exist");
    panel("Schedules").contains(".item-title", exactly(theirs.title)).should("not.exist");
    allSchedules().then((list) => {
      expect(list.map((s) => s.exam)).to.include(mine.name).and.to.include(open.name).and.not.to.include(theirs.name);
      panel("Schedules").find("h2 .count").should("have.text", String(list.length));
    });

    cy.get('section.view:visible button[aria-label="Next month"]').click();
    dayCell(10).find(eventOf(mine.title)).should("exist");
    dayCell(10).find(eventOf(open.title)).should("exist");
    dayCell(10).find(eventOf(theirs.title)).should("not.exist");
  });
});
