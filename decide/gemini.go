// This file adapts the Decisions API of Gemini:
// https://aistudio.google.com/docs/decisions-api

package decide

import (
	"encoding/json"
	"net/http"
	"slices"
)

const geminiModel = "gemini-decision-2"

// geminiKey names the question in a request and its answer in the response.
const geminiKey = "q0"

// Gemini is the provider of the model Gemini Decision 2.
var Gemini = Provider{
	Name:      "Gemini",
	KeyVar:    "GEMINI_API_KEY",
	ModelName: geminiModel,
	Price:     0.10, // https://aistudio.google.com/docs/pricing
	url:       "https://generativelanguage.googleapis.com/v1beta/decisions",
	setKey:    func(h http.Header, key string) { h.Set("x-goog-api-key", key) },
	request:   newGeminiRequest,
	answer:    geminiAnswer,
	// This was within 10% of the real number for whole repositories.
	tokens: func(bytes int) int { return bytes/3 + 40 },
}

type geminiRequest struct {
	Model     string                    `json:"model"`
	Input     string                    `json:"input"`
	Questions map[string]geminiQuestion `json:"questions"`
}

type geminiQuestion struct {
	Type         string          `json:"type"`
	Instructions string          `json:"instructions"`
	Criteria     *geminiCriteria `json:"criteria,omitempty"`
}

type geminiCriteria struct {
	True  string `json:"true_description,omitempty"`
	False string `json:"false_description,omitempty"`
}

func newGeminiRequest(q Question, text string) any {
	question := geminiQuestion{Type: "noul", Instructions: q.Statement}
	if q.TrueWhen != "" || q.FalseWhen != "" {
		question.Criteria = &geminiCriteria{q.TrueWhen, q.FalseWhen}
	}
	return geminiRequest{Model: geminiModel, Input: text, Questions: map[string]geminiQuestion{geminiKey: question}}
}

// geminiRefusals holds the error codes of a request that a filter blocked.
// Other errors, such as a wrong key, have the same HTTP status.
var geminiRefusals = []any{"safety", "prohibited_content", "blocklist", "image_safety", "content_blocked"}

// geminiAnswer reads the body of a response. The answer has no probability if
// the body is not JSON, such as an error page, and the sender reports that.
func geminiAnswer(body []byte) response {
	var r struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Usage struct {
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
		probability: r.Answers[geminiKey].Noul,
		refused:     r.Feedback.BlockReason != "" || slices.Contains(geminiRefusals, r.Error.Code),
		badKey:      badKey,
		message:     r.Error.Message,
		tokens:      r.Usage.Tokens,
	}
}
