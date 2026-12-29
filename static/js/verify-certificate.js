// Certificate verification page (<div x-data="verifyCertificate()">). The
// template draws the result; everything the server returns is text.
function verifyCertificate() {
  return {
    id: "",
    busy: false,
    // The certificate that was found, or null.
    cert: null,
    // Why nothing is shown for the last lookup; empty before the first one.
    error: "",

    init() {
      this.id = this.$el.dataset.id || "";
      if (this.id.trim()) this.verify();
    },

    // Only an uploaded image is shown as a partner logo.
    logo() {
      var c = this.cert;
      return c && c.partner_logo && /^\/uploads\/[A-Za-z0-9._-]+$/.test(c.partner_logo) ? c.partner_logo : "";
    },

    verify() {
      var id = this.id.trim();
      if (!id) return;
      this.busy = true;
      this.cert = null;
      this.error = "";
      invigil.call({
        method: "certificate.verify_certificate",
        args: { cert_id: id },
        silent: true,
        callback: (r) => {
          var msg = r && r.message;
          if (msg && msg.found) this.cert = msg;
          else this.error = (msg && msg.error) || "Certificate not found.";
        },
        error: (err) => {
          this.error = (err.responseJSON && err.responseJSON.message) || "Something went wrong. Please try again.";
        },
        always: () => {
          this.busy = false;
        },
      });
    },
  };
}
