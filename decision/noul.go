// This file holds what the APIs of Gemini and System One have in common. Both
// call a yes/no question noul, and match questions and answers by a key.

package decision

import "fmt"

func noulKey(question int) string {
	// It names the question in a request and its answer in the response.
	return fmt.Sprintf("q%d", question)
}

type noulQuestion struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria,omitempty"`
}

func noulQuestions(questions []Question, criteria func(trueWhen, falseWhen string) any) map[string]noulQuestion {
	out := map[string]noulQuestion{}
	for i, q := range questions {
		n := noulQuestion{Type: "noul", Instructions: q.Statement}
		if q.TrueWhen != "" || q.FalseWhen != "" {
			n.Criteria = criteria(q.TrueWhen, q.FalseWhen)
		}
		out[noulKey(i)] = n
	}
	return out
}

// noulAnswers are the answers in a response by the key of their question.
type noulAnswers map[string]struct {
	Type string   `json:"type"`
	Noul *float64 `json:"noul"`
}

func (a noulAnswers) verdicts() []Verdict {
	var out []Verdict
	for {
		answer := a[noulKey(len(out))]
		switch {
		case answer.Type == "refusal":
			out = append(out, Verdict{Refused: true})
		case answer.Noul != nil:
			out = append(out, Verdict{Probability: *answer.Noul})
		default:
			return out
		}
	}
}
