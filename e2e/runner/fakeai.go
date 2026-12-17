package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// A one-pixel PNG, for "generated" images.
const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

var (
	examCountRe = regexp.MustCompile(`Generate exactly (\d+) \w+ difficulty questions of type "([^"]+)"`)
	quizCountRe = regexp.MustCompile(`Generate exactly (\d+) multiple-choice questions`)
)

// fakeAI answers the server's chat-completion calls the way the real
// provider would, with fixed content the tests can look for:
//
//	exam questions   "E2E generated question <n>", option "Right answer <n>" correct
//	typed questions  accepted answer "answer <n>"
//	quiz questions   "E2E quiz question <n>", "Right <n>" correct
//	help text        "E2E generated help text."
//	images           a one-pixel PNG
//
// A prompt containing "E2E-FAIL" gets an error, to test how one is shown.
func fakeAI(lo *log.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Modalities []string `json:"modalities"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Messages) == 0 {
			fail(w, http.StatusBadRequest, "bad request")
			return
		}
		all := ""
		for _, m := range in.Messages {
			all += m.Content + "\n"
		}
		if strings.Contains(all, "E2E-FAIL") {
			fail(w, http.StatusInternalServerError, "asked to fail")
			return
		}

		message := map[string]any{"role": "assistant"}
		switch {
		case len(in.Modalities) > 0:
			message["content"] = ""
			message["images"] = []any{map[string]any{"image_url": map[string]string{"url": "data:image/png;base64," + pixelPNG}}}

		case examCountRe.MatchString(all):
			m := examCountRe.FindStringSubmatch(all)
			n, _ := strconv.Atoi(m[1])
			qs := []map[string]any{}
			for i := 1; i <= n; i++ {
				q := map[string]any{"question": fmt.Sprintf("E2E generated question %d", i)}
				if m[2] == "Choices" {
					q["options"] = []map[string]any{
						{"text": fmt.Sprintf("Right answer %d", i), "is_correct": true, "explanation": "Because it is right."},
						{"text": fmt.Sprintf("Wrong answer %d-a", i), "is_correct": false, "explanation": "No."},
						{"text": fmt.Sprintf("Wrong answer %d-b", i), "is_correct": false, "explanation": "No."},
						{"text": fmt.Sprintf("Wrong answer %d-c", i), "is_correct": false, "explanation": "No."},
					}
				} else {
					q["possible_answers"] = []string{fmt.Sprintf("answer %d", i)}
					q["explanation"] = "The accepted answer."
				}
				qs = append(qs, q)
			}
			b, _ := json.Marshal(qs)
			message["content"] = string(b)

		case quizCountRe.MatchString(all):
			n, _ := strconv.Atoi(quizCountRe.FindStringSubmatch(all)[1])
			qs := []map[string]any{}
			for i := 1; i <= n; i++ {
				qs = append(qs, map[string]any{
					"question": fmt.Sprintf("E2E quiz question %d", i),
					"option_1": fmt.Sprintf("Right %d", i), "option_2": fmt.Sprintf("Wrong %d-a", i),
					"option_3": fmt.Sprintf("Wrong %d-b", i), "option_4": fmt.Sprintf("Wrong %d-c", i),
					"correct_option": 1,
				})
			}
			b, _ := json.Marshal(qs)
			message["content"] = string(b)

		case strings.Contains(all, "expert tutor"):
			message["content"] = "<p>E2E generated help text.</p>"

		default:
			lo.Printf("fake AI: a prompt it does not know: %.120q", all)
			fail(w, http.StatusBadRequest, "unknown prompt")
			return
		}
		reply(w, map[string]any{"choices": []any{map[string]any{"message": message}}})
	}
}
