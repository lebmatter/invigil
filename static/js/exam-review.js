// Answer review (/exam/<submission>/review): the questions at the left,
// the one picked at the right. The page draws every question; this keeps
// which one is open and which the filter shows. Each row of the list
// carries its result in data-state.
function answerReview(count) {
	return {
		sel: 0,
		filter: "all",
		states: [],

		init() {
			this.states = Array.from(this.$refs.list ? this.$refs.list.querySelectorAll("[data-state]") : [])
				.map(function (el) { return el.dataset.state; });
		},

		shown(i) { return this.filter === "all" || this.states[i] === this.filter; },
		any() { for (var i = 0; i < count; i++) if (this.shown(i)) return true; return false; },

		// Previous and Next keep to the questions the filter shows.
		prev() { for (var i = this.sel - 1; i >= 0; i--) if (this.shown(i)) return i; return -1; },
		next() { for (var i = this.sel + 1; i < count; i++) if (this.shown(i)) return i; return -1; },

		pick(i) {
			if (i < 0 || i >= count) return;
			this.sel = i;
			var self = this;
			this.$nextTick(function () {
				var row = self.$refs.list && self.$refs.list.querySelectorAll("[data-state]")[i];
				if (row) row.scrollIntoView({ block: "nearest" });
			});
		},

		// A filter that hides the open question opens its first one.
		keepVisible() {
			if (this.shown(this.sel)) return;
			for (var i = 0; i < count; i++) if (this.shown(i)) return this.pick(i);
		},

		// Arrow keys step through the questions, outside form fields.
		key(e) {
			if (e.altKey || e.ctrlKey || e.metaKey || /^(INPUT|SELECT|TEXTAREA)$/.test(e.target.tagName)) return;
			if (e.key === "ArrowDown" || e.key === "ArrowRight") { e.preventDefault(); this.pick(this.next()); }
			if (e.key === "ArrowUp" || e.key === "ArrowLeft") { e.preventDefault(); this.pick(this.prev()); }
		},
	};
}
