// Registration page of a public exam. The schedule is named by the code in
// the button's data-schedule-id. A free exam registers in one call; a paid
// one opens the payment gateway's checkout and registers once the server
// has verified the payment.
$(function () {
  function done(message) {
    frappe.msgprint({ title: "Success", message: message, indicator: "green" });
    setTimeout(function () {
      window.location.href = "/dashboard?tab=upcoming";
    }, 1500);
  }

  function restore($btn, label) {
    $btn.prop("disabled", false).html(label);
    if (window.feather) window.feather.replace();
  }

  // ---- free -----------------------------------------------------------------
  var $register = $("#register-btn");
  var registerLabel = $register.html();
  $register.on("click", function () {
    $register.prop("disabled", true).text("Registering…");
    frappe.call({
      method: "payment.register_for_free",
      args: { schedule_id: $register.data("schedule-id") },
      callback: function () {
        done("Registration complete! Redirecting to dashboard…");
      },
      error: function () {
        restore($register, registerLabel);
      },
    });
  });

  // ---- paid -----------------------------------------------------------------
  var $pay = $("#pay-btn");
  var payLabel = $pay.html();

  function verify(response) {
    $pay.text("Verifying payment…");
    frappe.call({
      method: "payment.verify_payment",
      args: {
        razorpay_order_id: response.razorpay_order_id,
        razorpay_payment_id: response.razorpay_payment_id,
        razorpay_signature: response.razorpay_signature,
      },
      callback: function () {
        done("Payment received and registration complete! Redirecting to dashboard…");
      },
      error: function () {
        restore($pay, payLabel);
      },
    });
  }

  $pay.on("click", function () {
    if (typeof window.Razorpay !== "function") {
      frappe.msgprint({ title: "Payment unavailable", message: "The payment page could not be loaded. Please try again." });
      return;
    }
    $pay.prop("disabled", true).text("Opening payment…");
    frappe.call({
      method: "payment.create_razorpay_order",
      args: { schedule_id: $pay.data("schedule-id") },
      callback: function (r) {
        var order = r.message;
        var checkout = new window.Razorpay({
          key: order.key_id,
          amount: order.amount,
          currency: order.currency,
          order_id: order.order_id,
          name: order.exam_title,
          description: "Exam registration",
          handler: verify,
          modal: {
            ondismiss: function () {
              restore($pay, payLabel);
            },
          },
        });
        checkout.on("payment.failed", function () {
          restore($pay, payLabel);
        });
        checkout.open();
      },
      error: function () {
        restore($pay, payLabel);
      },
    });
  });
});
