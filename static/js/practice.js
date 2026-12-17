// The practice page (/practice): the exam page over a demo paper, for
// getting used to it before a real exam.
//
// Nothing of a practice run reaches the server. This file takes the place of
// the exam page's API (examCall in examutils.js hands its calls here) and
// answers them from memory: the paper, the answers, the chat and the timer
// live in this tab's sessionStorage, so the run survives the reload after
// "Start exam" and an accidental refresh, and is gone when the tab closes.
(function () {
    "use strict";

    if (typeof exam === "undefined" || !exam || !exam.practice) return;

    var KEY = "invigil-practice";
    var HOLD = {}; // returned by a handler that is leaving the page

    function load() {
        try {
            return JSON.parse(window.sessionStorage.getItem(KEY) || "null");
        } catch (e) {
            return null;
        }
    }

    function save() {
        try {
            window.sessionStorage.setItem(KEY, JSON.stringify(state));
        } catch (e) {}
    }

    function clear() {
        try {
            window.sessionStorage.removeItem(KEY);
        } catch (e) {}
    }

    function fresh() {
        return { paper: window.practicePaper, end_time: null, current_qs: 1, answers: {}, messages: [], seq: 0 };
    }

    // The server draws a new paper for every page it renders. A run under
    // way keeps the paper it began with; the instructions page begins a new run.
    var started = exam.submission_status === "Started";
    var state = started ? load() : null;
    if (!state || !state.paper || (state.end_time && new Date(state.end_time) <= new Date())) {
        state = fresh();
    }
    window.practicePaper = state.paper;
    if (started) {
        if (!state.end_time) {
            state.end_time = new Date(Date.now() + exam.duration * 60000).toISOString();
        }
        exam.end_time = state.end_time;
        exam.current_qs = state.current_qs || 1;
        if (!state.messages.length) {
            addMessage("Proctor", "General",
                "Welcome to the practice run. In a real exam this chat reaches your proctor; here the replies are automatic.");
        }
    }
    save();

    // Every message needs its own timestamp: the chat lists them by it.
    function addMessage(from, type, text) {
        state.seq += 1;
        state.messages.push({
            creation: new Date(Date.now() + state.seq).toISOString(),
            from: from,
            message: text,
            type_of_message: type,
        });
    }

    function question(no) {
        return state.paper.questions[no - 1];
    }

    function normalise(q, answer) {
        answer = String(answer == null ? "" : answer).trim();
        if (q.type !== "Choices") return answer;
        return answer.split(",").map(function (p) { return p.trim(); }).filter(Boolean).sort().join(",");
    }

    var handlers = {
        "submission.exam_overview": function () {
            var out = {
                exam_submission: exam.exam_submission,
                submitted: {},
                total_questions: state.paper.questions.length,
                total_answered: 0,
                total_marked_for_later: 0,
                total_not_attempted: 0,
            };
            state.paper.questions.forEach(function (q) {
                var a = state.answers[q.qs_no];
                if (!a || (!a.answer && !a.marked)) {
                    out.total_not_attempted += 1;
                    return;
                }
                out.submitted[q.qs_no] = { name: q.name, marked_for_later: a.marked, answer: a.answer };
                if (a.marked) out.total_marked_for_later += 1;
                else out.total_answered += 1;
            });
            return out;
        },

        "submission.get_question": function (args) {
            var q = question(parseInt(args.qsno, 10) || 1) || question(1);
            var a = state.answers[q.qs_no] || { answer: "", marked: false };
            state.current_qs = q.qs_no;
            save();
            var view = Object.assign({}, q, { answer: a.answer, marked_for_later: a.marked });
            delete view.correct;
            return view;
        },

        "submission.submit_question_response": function (args) {
            var q = question(parseInt(args.qs_no, 10));
            if (!q) return { qs_name: args.qs_name, qs_no: args.qs_no };
            var answer = normalise(q, args.answer);
            state.answers[q.qs_no] = { answer: answer, marked: !!Number(args.markdflater) };
            save();
            var out = { qs_name: q.name, qs_no: q.qs_no };
            // As in a real exam, correctness is told only where the help
            // is shown after a wrong answer.
            if (q.type === "Choices" && q.help_show === "After wrong answer") {
                out.is_correct = answer === q.correct ? 1 : 0;
            }
            return out;
        },

        "submission.post_exam_message": function (args) {
            var type = args.type_of_message || "General";
            // A critical message ends a real exam. Nothing ends a practice run.
            if (type === "Critical") type = "Warning";
            addMessage("Candidate", type, String(args.message || ""));
            if (type === "General") {
                addMessage("Proctor", "General",
                    "This is a practice run, so nobody is reading along. In a real exam your proctor replies here.");
            }
            save();
            return null;
        },

        "submission.exam_messages": function () {
            return { messages: state.messages };
        },

        "submission.start_exam": function () {
            state = fresh();
            state.end_time = new Date(Date.now() + exam.duration * 60000).toISOString();
            save();
            window.location.assign("/practice?started=1");
            return HOLD;
        },

        "submission.end_exam": function () {
            clear();
            window.location.assign("/practice?done=1");
            return HOLD;
        },
    };

    // What examCall does on this page. It keeps frappe.call's contract: the
    // answer comes later, in a `{message: ...}` envelope, to callback and
    // success and as the returned promise. Calls with no handler (tracking
    // data, upload URLs) are answered with nothing.
    window.examTransport = function (opts) {
        return new Promise(function (resolve) {
            window.setTimeout(function () {
                var handler = handlers[opts.method];
                var out = handler ? handler(opts.args || {}) : null;
                if (out === HOLD) return;
                var data = { message: out };
                if (opts.callback) opts.callback(data);
                if (opts.success) opts.success(data);
                if (opts.always) opts.always();
                resolve(data);
            }, 0);
        });
    };
})();
