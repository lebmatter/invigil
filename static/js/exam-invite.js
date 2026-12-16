// Invitation page: accept the invite behind the button's code.
$(function () {
  var $btn = $("#accept-invite");
  var label = $btn.html();

  $btn.on("click", function () {
    $btn.prop("disabled", true).text("Processing...");

    frappe.call({
      method: "schedule.accept_invitation",
      args: { invite_code: $btn.data("invite-code") },
      callback: function (r) {
        frappe.show_alert({ message: r.message.message, indicator: "green" });
        setTimeout(function () {
          window.location.href = "/dashboard?tab=upcoming";
        }, 1500);
      },
      error: function () {
        $btn.prop("disabled", false).html(label);
      },
    });
  });
});
