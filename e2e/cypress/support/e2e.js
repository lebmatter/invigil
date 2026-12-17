// Loaded before every spec.
import "./commands";

// A page script that throws is a bug worth failing on, with one exception:
// browsers report a benign "ResizeObserver loop" notice as an error.
Cypress.on("uncaught:exception", (err) => {
  if (/ResizeObserver loop/.test(err.message)) return false;
  return undefined;
});
