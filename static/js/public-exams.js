// Registration page of a public exam. The schedule is named by the code in
// the button's data-schedule-id. Paying (the #pay-btn flow) arrives with the
// payments work; a free exam registers in one call.
$(function () {
  var $btn = $("#register-btn");
  var label = $btn.html();

  $btn.on("click", function () {
    $btn.prop("disabled", true).text("Registering…");

    frappe.call({
      method: "payment.register_for_free",
      args: { schedule_id: $btn.data("schedule-id") },
      callback: function () {
        frappe.msgprint({
          title: "Success",
          message: "Registration complete! Redirecting to dashboard…",
          indicator: "green",
        });
        setTimeout(function () {
          window.location.href = "/dashboard?tab=upcoming";
        }, 1500);
      },
      error: function () {
        $btn.prop("disabled", false).html(label);
        if (window.feather) window.feather.replace();
      },
    });
  });
});
