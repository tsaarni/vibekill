// This file adapts the Decisions API of Gemini:
// https://aistudio.google.com/docs/decisions-api

package decision

import (
	"encoding/json"
	"net/http"
	"slices"
)

// gemini is the Decisions API of Google.
var gemini = api{
	setKey: func(h http.Header, key string) { h.Set("x-goog-api-key", key) },
	request: func(model string, questions []Question, text string) any {
		return geminiRequest{model, text, noulQuestions(questions, func(trueWhen, falseWhen string) any {
			return geminiCriteria{trueWhen, falseWhen}
		})}
	},
	answer: geminiAnswer,
	// This was within 2% of the real number for 45 and 178 functions, with 1 to 18
	// questions.
	tokens: func(bytes int) int { return bytes/3 + 40 },
}

type geminiRequest struct {
	Model     string                  `json:"model"`
	Input     string                  `json:"input"`
	Questions map[string]noulQuestion `json:"questions"`
}

type geminiCriteria struct {
	True  string `json:"true_description,omitempty"`
	False string `json:"false_description,omitempty"`
}

// geminiRefusals holds the error codes of a request that a filter blocked.
// Other errors, such as a wrong key, have the same HTTP status.
var geminiRefusals = []any{"safety", "prohibited_content", "blocklist", "image_safety", "content_blocked"}

func geminiAnswer(body []byte) response {
	var r struct {
		Answers noulAnswers `json:"answers"`
		Usage   struct {
			Tokens int `json:"total_input_tokens"`
		} `json:"usage"`
		// Feedback has a reason if a filter blocked the text, and then there
		// are no answers. The documentation has this and the error codes.
		Feedback struct {
			BlockReason string `json:"block_reason"`
		} `json:"prompt_feedback"`
		Error struct {
			// Code is a word or a number.
			Code    any    `json:"code"`
			Message string `json:"message"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return response{}
	}
	badKey := false
	for _, d := range r.Error.Details {
		badKey = badKey || d.Reason == "API_KEY_INVALID"
	}
	return response{
		verdicts: r.Answers.verdicts(),
		refused:  r.Feedback.BlockReason != "" || slices.Contains(geminiRefusals, r.Error.Code),
		badKey:   badKey,
		message:  r.Error.Message,
		tokens:   r.Usage.Tokens,
	}
}
