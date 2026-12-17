// Registration page of a public exam. The schedule is named by the code in
// the button's data-schedule-id (<button x-data="examRegister()" ...>). A
// free exam registers in one call; a paid one opens the payment gateway's
// checkout and registers once the server has verified the payment.
function examRegister() {
  return {
    // What the button says while it is working; empty when it is idle.
    progress: "",

    done(message) {
      frappe.msgprint({ title: "Success", message: message, indicator: "green" });
      setTimeout(function () {
        window.location.href = "/dashboard?tab=upcoming";
      }, 1500);
    },

    restore() {
      this.progress = "";
    },

    // ---- free ---------------------------------------------------------------
    register() {
      this.progress = "Registering…";
      frappe.call({
        method: "payment.register_for_free",
        args: { schedule_id: this.$root.dataset.scheduleId },
        callback: () => this.done("Registration complete! Redirecting to dashboard…"),
        error: () => this.restore(),
      });
    },

    // ---- paid ---------------------------------------------------------------
    verify(response) {
      this.progress = "Verifying payment…";
      frappe.call({
        method: "payment.verify_payment",
        args: {
          razorpay_order_id: response.razorpay_order_id,
          razorpay_payment_id: response.razorpay_payment_id,
          razorpay_signature: response.razorpay_signature,
        },
        callback: () => this.done("Payment received and registration complete! Redirecting to dashboard…"),
        error: () => this.restore(),
      });
    },

    pay() {
      if (typeof window.Razorpay !== "function") {
        frappe.msgprint({ title: "Payment unavailable", message: "The payment page could not be loaded. Please try again." });
        return;
      }
      this.progress = "Opening payment…";
      frappe.call({
        method: "payment.create_razorpay_order",
        args: { schedule_id: this.$root.dataset.scheduleId },
        callback: (r) => {
          var order = r.message;
          var checkout = new window.Razorpay({
            key: order.key_id,
            amount: order.amount,
            currency: order.currency,
            order_id: order.order_id,
            name: order.exam_title,
            description: "Exam registration",
            handler: (response) => this.verify(response),
            modal: {
              ondismiss: () => this.restore(),
            },
          });
          checkout.on("payment.failed", () => this.restore());
          checkout.open();
        },
        error: () => this.restore(),
      });
    },
  };
}
