// Cypress configuration for Invigil's end-to-end tests.
//
// The tests need a running throwaway Invigil and its control API; the
// runner (e2e/runner) starts both and passes their addresses in the
// environment. Use `make test-e2e` rather than starting Cypress directly.
const { defineConfig } = require("cypress");

module.exports = defineConfig({
  e2e: {
    baseUrl: process.env.CYPRESS_BASE_URL || "http://127.0.0.1:9100",
    specPattern: "cypress/e2e/**/*.cy.js",
    supportFile: "cypress/support/e2e.js",
    viewportWidth: 1440,
    viewportHeight: 900,
    video: false,
    defaultCommandTimeout: 8000,
    // One retry in a headless run: the pages poll and debounce, and a run
    // should not fail on a single missed beat.
    retries: { runMode: 1, openMode: 0 },
    setupNodeEvents(on, config) {
      // Where the runner put things. None of it is secret: the admin and
      // its password exist only in the throwaway database of one run.
      config.expose = Object.assign({}, config.expose, {
        controlUrl: process.env.CYPRESS_controlUrl || "http://127.0.0.1:9101",
        adminEmail: process.env.CYPRESS_adminEmail || "admin@e2e.test",
        adminPassword: process.env.CYPRESS_adminPassword || "e2e-admin-password",
      });
      on("before:browser:launch", (browser, launchOptions) => {
        // The exam page asks for the camera and the screen. Give Chromium
        // browsers a fake device and no permission prompt.
        if (browser.family === "chromium" && browser.name !== "electron") {
          launchOptions.args.push("--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream");
        }
        return launchOptions;
      });
      return config;
    },
  },
});
