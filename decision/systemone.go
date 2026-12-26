// This file adapts the System One API of TypeSafe:
// https://docs.typesafe.ai/api/system-one.md

package decision

import (
	"encoding/json"
	"net/http"
	"strings"
)

// systemOne is the System One API of TypeSafe. OpenRouter and other
// servers offer the same API.
var systemOne = api{
	setKey: func(h http.Header, key string) { h.Set("Authorization", "Bearer "+key) },
	request: func(model string, questions []Question, text string) any {
		return systemOneRequest{model, text, noulQuestions(questions, func(trueWhen, falseWhen string) any {
			return systemOneCriteria{trueWhen, falseWhen}
		})}
	},
	answer: systemOneAnswer,
	// This was about 10% above the real number for all code of vibekill, in 489
	// requests with 1 or 2 questions.
	tokens: func(bytes int) int { return bytes/3 + 260 },
}

type systemOneRequest struct {
	Model     string                  `json:"model"`
	State     string                  `json:"state"`
	Questions map[string]noulQuestion `json:"questions"`
}

type systemOneCriteria struct {
	True  string `json:"true,omitempty"`
	False string `json:"false,omitempty"`
}

func systemOneAnswer(body []byte) response {
	var r struct {
		Answers noulAnswers `json:"answers"`
		Usage   struct {
			Tokens int `json:"input_tokens"`
			// Cost is set only by OpenRouter.
			Cost *float64 `json:"cost"`
		} `json:"usage"`
		// TypeSafe describes an error in Detail, and OpenRouter in Error.
		Detail json.RawMessage `json:"detail"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return response{}
	}
	return response{
		verdicts: r.Answers.verdicts(),
		message:  errorText(r.Detail) + errorText(r.Error),
		tokens:   r.Usage.Tokens,
		cost:     r.Usage.Cost,
	}
}

func errorText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var object struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &object) == nil && object.Message != "" {
		return object.Message
	}
	// This is a list if fields of the request are not valid.
	var invalid []struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(raw, &invalid) == nil {
		var messages []string
		for _, field := range invalid {
			messages = append(messages, field.Msg)
		}
		return strings.Join(messages, ", ")
	}
	return string(raw)
}
