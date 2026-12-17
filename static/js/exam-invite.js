// Invitation page: accept the invite behind the button's code
// (<button x-data="examInvite()" data-invite-code="...">).
function examInvite() {
  return {
    busy: false,

    accept() {
      this.busy = true;
      frappe.call({
        method: "schedule.accept_invitation",
        args: { invite_code: this.$root.dataset.inviteCode },
        callback: function (r) {
          frappe.show_alert({ message: r.message.message, indicator: "green" });
          setTimeout(function () {
            window.location.href = "/dashboard?tab=upcoming";
          }, 1500);
        },
        error: () => {
          this.busy = false;
        },
      });
    },
  };
}
