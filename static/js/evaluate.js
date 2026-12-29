/**
 * Evaluation page - Alpine.js app.
 *
 * The page is drawn by templates/pages/evaluate.html from this state. A
 * candidate's answer and an evaluator's note are text (x-text / x-model);
 * only the question, which the server has already sanitised, is HTML.
 */
function evaluationApp() {
  return {
    assignedExams: window.evaluationData?.assignedExams || [],
    currentExam: null,
    currentSubmissionId: null,
    answers: [],
    currentQuestionIndex: 0,
    currentQuestionSeqNo: null,
    unsavedChanges: false,
    loading: false,

    // The mark and feedback being edited for the current question.
    form: { mark: '0.0', feedback: '' },

    showQuestionNavPanel: false,
    showFinishButton: false,

    // The answer on screen, or null before one is chosen.
    get current() {
      if (this.loading || this.currentQuestionSeqNo === null) return null;
      return this.answers[this.currentQuestionIndex] || null;
    },

    isChoices(answer) {
      return answer.question_type === 'Choices';
    },

    isDone(answer) {
      return answer.evaluation_status === 'Done' || answer.evaluation_status === 'Auto';
    },

    // 0.0, 0.5, ... up to the question's maximum.
    markOptions(maxMarks) {
      const options = [];
      for (let i = 0; i <= maxMarks; i += 0.5) options.push(i.toFixed(1));
      return options;
    },

    alert(message, indicator) {
      invigil.show_alert({ message: message, indicator: indicator });
    },

    async apiCall(options) {
      try {
        return await authApiCall(options);
      } catch (error) {
        console.error('API call failed:', error);
        this.alert('API call failed: ' + error.message, 'red');
        throw error;
      }
    },

    discardUnsaved() {
      return !this.unsavedChanges || confirm('You have unsaved changes. Do you want to continue without saving?');
    },

    async loadExamSubmission(examId, submissionId) {
      if (!this.discardUnsaved()) return;

      this.unsavedChanges = false;
      this.currentExam = examId;
      this.currentSubmissionId = submissionId;
      this.loading = true;

      try {
        const data = await this.apiCall({
          method: 'evaluate.get_submission_details',
          args: { exam_id: examId, submission_id: submissionId }
        });

        if (data.message && data.message.success) {
          this.answers = data.message.answers.sort((a, b) => a.seq_no - b.seq_no);
          this.showQuestionNavPanel = true;
          this.loading = false;
          this.currentQuestionSeqNo = null;

          if (this.answers.length > 0) {
            this.showQuestion(this.answers[0].seq_no);
          }
          this.checkAllEvaluated();
        }
      } catch (error) {
        console.error('Failed to load exam submission:', error);
      }
    },

    showQuestion(seqNo) {
      if (!this.discardUnsaved()) return;

      const questionSeqNo = parseInt(seqNo, 10);
      if (isNaN(questionSeqNo)) return;

      const answerIndex = this.answers.findIndex(a => a.seq_no === questionSeqNo);
      if (answerIndex === -1) return;

      const answer = this.answers[answerIndex];
      if (!answer || !answer.question) return;

      this.currentQuestionIndex = answerIndex;
      this.currentQuestionSeqNo = questionSeqNo;
      this.form = {
        mark: parseFloat(answer.mark || 0).toFixed(1),
        feedback: answer.evaluator_response || ''
      };
      this.unsavedChanges = false;
    },

    async saveMark() {
      const answer = this.current;
      if (!answer) return;

      const questionId = answer.exam_question;
      const mark = this.form.mark;
      const feedback = this.form.feedback;

      try {
        const data = await this.apiCall({
          method: 'evaluate.save_marks',
          args: {
            question_id: questionId,
            marks: mark,
            feedback: feedback,
            submission_id: this.currentSubmissionId
          }
        });

        if (data.message && data.message.success) {
          this.unsavedChanges = false;

          answer.mark = mark;
          answer.evaluator_response = feedback;
          answer.evaluation_status = 'Done';

          this.alert('Mark saved successfully', 'green');
          this.checkAllEvaluated();
        }
      } catch (error) {
        console.error('Failed to save mark:', error);
      }
    },

    checkAllEvaluated() {
      if (!this.answers || this.answers.length === 0) {
        this.showFinishButton = false;
        return;
      }
      this.showFinishButton = !this.answers.some(a => a.evaluation_status === 'Pending');
    },

    async finishEvaluation() {
      if (!this.currentSubmissionId) {
        this.alert('No active submission to finish evaluation', 'red');
        return;
      }

      if (!confirm('Are you sure you want to finish evaluation? This will mark the evaluation as complete.')) {
        return;
      }

      try {
        const data = await this.apiCall({
          method: 'evaluate.finish_evaluation',
          args: { submission_id: this.currentSubmissionId }
        });

        if (data.message && data.message.success) {
          this.alert('Evaluation marked as finished', 'green');
          this.showFinishButton = false;
          setTimeout(() => { window.location.reload(); }, 1000);
        }
      } catch (error) {
        console.error('Failed to finish evaluation:', error);
      }
    }
  };
}

window.evaluationApp = evaluationApp;
