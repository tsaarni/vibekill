package decide

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsaarni/vibekill"
)

// TestGemini checks the request, which failures are tried again, and that no
// error contains the key.
func TestGemini(t *testing.T) {
	const key = "secret-key"
	const answer = `{"answers": {"q1": {"type": "noul", "noul": 0.5}, "q0": {"type": "noul", "noul": 0.25, "confidence": 0.75}}, "usage": {"total_input_tokens": 7}}`
	type reply struct {
		status int
		body   string
	}
	tests := []struct {
		name    string
		replies []reply
		// err is in the error, or "" if there is none.
		err string
	}{
		{"answer", []reply{{200, answer}}, ""},
		{"second try", []reply{{503, ""}, {200, answer}}, ""},
		{"rate limit once", []reply{{429, ""}, {200, answer}}, ""},
		{"rate limit", []reply{{429, ""}, {429, ""}}, ErrRateLimit.Error()},
		{"down", []reply{{503, ""}, {503, ""}}, "503"},
		{"bad key", []reply{{400, `{"error": {"code": 400, "message": "key ` + key + ` is not valid"}}`}}, "400 Bad Request: key [key] is not valid"},
		{"refused", []reply{{400, `{"error": {"code": "safety", "message": "blocked"}}`}}, ErrRefused.Error()},
		{"refused without an error", []reply{{200, `{"prompt_feedback": {"block_reason": "other"}}`}}, ErrRefused.Error()},
		{"redirect", []reply{{302, ""}}, "302"},
		{"no probability", []reply{{200, `{"answers": {}}`}}, "no probability"},
		{"one answer missing", []reply{{200, `{"answers": {"q0": {"noul": 0.25}}}`}}, "no probability"},
		{"not JSON", []reply{{200, "<html>" + key}}, "no probability"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got == len(tt.replies) {
					t.Error("more requests than expected")
					return
				}
				if r.Header.Get("x-goog-api-key") != key {
					t.Error("the request has no key")
				}
				body, _ := io.ReadAll(r.Body)
				want := `{"model":"gemini-decision-2","input":"code","questions":{"q0":{"type":"noul","instructions":"S","criteria":{"false_description":"F"}},"q1":{"type":"noul","instructions":"T"}}}`
				if string(body) != want {
					t.Errorf("request is %s, want %s", body, want)
				}
				w.Header().Set("Location", "/other")
				w.WriteHeader(tt.replies[got].status)
				io.WriteString(w, tt.replies[got].body)
				got++
			}))
			defer srv.Close()
			provider := Gemini
			provider.url = srv.URL
			s := newSender(provider, key)
			s.wait = time.Millisecond
			p, err := s.ask(context.Background(), []Question{{Statement: "S", FalseWhen: "F"}, {Statement: "T"}}, "code")
			switch {
			case tt.err == "" && (err != nil || !slices.Equal(p.Probabilities, []float64{0.25, 0.5}) || p.Tokens != 7):
				t.Errorf("got %v, %v, want 0.25, 0.5 and 7 tokens", p, err)
			case tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)):
				t.Errorf("got error %v, want %q", err, tt.err)
			case err != nil && strings.Contains(err.Error(), key):
				t.Errorf("the error contains the key: %v", err)
			}
			if got != len(tt.replies) {
				t.Errorf("got %d requests, want %d", got, len(tt.replies))
			}
		})
	}
}

// TestErrorPlace checks that an error names the place in the code only if it is
// about that code.
func TestErrorPlace(t *testing.T) {
	const badKey = `{"error": {"code": 400, "message": "bad", "details": [{"reason": "API_KEY_INVALID"}]}}`
	for _, tt := range []struct {
		status     int
		body, want string
	}{
		{400, `{"error": {"code": 400, "message": "too long"}}`, "a.go:3:1: Gemini answered 400 Bad Request: too long"},
		{400, badKey, "Gemini answered 400 Bad Request: bad"},
		{403, "", "Gemini answered 403 Forbidden"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tt.status)
			io.WriteString(w, tt.body)
		}))
		provider := Gemini
		provider.url = srv.URL
		at := vibekill.Pos{File: "a.go", Line: 3, Column: 1}
		_, err := Ask(context.Background(), provider.Model("key"), Requests([]Case{{Subject: Subject{Pos: at}}}))
		srv.Close()
		if err == nil || err.Error() != tt.want {
			t.Errorf("got error %v, want %q", err, tt.want)
		}
	}
}

// TestAskCancels checks that a failed request stops the ones that are still
// running, and that its error is returned.
func TestAskCancels(t *testing.T) {
	failed := errors.New("failed")
	m := func(ctx context.Context, _ []Question, text string) (Answer, error) {
		if text == "bad" {
			return Answer{}, failed
		}
		<-ctx.Done()
		return Answer{}, ctx.Err()
	}
	cases := make([]Case, 3*parallel)
	for i := range cases {
		cases[i].Text = strconv.Itoa(i)
		cases[i].Span.Start.Line = i
	}
	cases[1].Text = "bad"
	if _, err := Ask(context.Background(), m, Requests(cases)); !errors.Is(err, failed) {
		t.Errorf("got error %v, want %v", err, failed)
	}
}
