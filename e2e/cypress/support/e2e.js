// Loaded before every spec.
import "./commands";

// A page script that throws is a bug worth failing on, with two exceptions.
Cypress.on("uncaught:exception", (err, runnable, promise) => {
  // Browsers report a benign "ResizeObserver loop" notice as an error.
  if (/ResizeObserver loop/.test(err.message)) return false;
  // A failed API call: the page shows the reason in a dialog (the tests
  // look for it there) and then lets the rejected promise go unhandled.
  // invigil.js marks these errors with the HTTP status.
  if (promise && typeof err.status === "number") return false;
  return undefined;
});
