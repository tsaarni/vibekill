package decision

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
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
			model := Model{URL: srv.URL, ID: "gemini-decision-2", API: "gemini"}
			s := newSender(model, key)
			s.wait = time.Millisecond
			p, err := s.ask(context.Background(), []Question{{Statement: "S", FalseWhen: "F"}, {Statement: "T"}}, "code")
			switch {
			case tt.err == "" && (err != nil || !reflect.DeepEqual(p.Verdicts, []Verdict{{Probability: 0.25}, {Probability: 0.5}}) || p.Tokens != 7):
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

// TestSystemOne checks the request, and how the answers and errors of TypeSafe and
// OpenRouter are read.
func TestSystemOne(t *testing.T) {
	cost := 0.25
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   Answer
		// err is the error after the name of the host, or "" if there is none.
		err string
	}{
		{"answer", 200, `{"answers": {"q1": {"type": "noul", "noul": 0.5}, "q0": {"type": "noul", "noul": 0.25}}, "usage": {"input_tokens": 7, "output_tokens": 2}}`,
			Answer{Verdicts: []Verdict{{Probability: 0.25}, {Probability: 0.5}}, Tokens: 7}, ""},
		{"OpenRouter", 200, `{"answers": {"q0": {"type": "refusal"}, "q1": {"type": "noul", "noul": 0.5, "confidence": 0.5}}, "usage": {"input_tokens": 7, "cost": 0.25}}`,
			Answer{Verdicts: []Verdict{{Refused: true}, {Probability: 0.5}}, Tokens: 7, Cost: &cost}, ""},
		{"text", 400, `{"detail": "too long"}`, Answer{}, " answered 400 Bad Request: too long"},
		{"unknown object", 400, `{"detail": {"code": "x"}}`, Answer{}, ` answered 400 Bad Request: {"code": "x"}`},
		{"list", 422, `{"detail": [{"loc": ["body"], "msg": "one"}, {"loc": ["body"], "msg": "two"}]}`, Answer{}, " answered 422 Unprocessable Entity: one, two"},
		{"OpenRouter error", 402, `{"error": {"code": 402, "message": "no credits"}}`, Answer{}, " answered 402 Payment Required: no credits"},
		{"no body", 401, "", Answer{}, " answered 401 Unauthorized"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "Bearer secret-key" {
					t.Errorf("Authorization is %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				want := `{"model":"jev","state":"code","questions":{"q0":{"type":"noul","instructions":"S","criteria":{"true":"T","false":"F"}},"q1":{"type":"noul","instructions":"U"}}}`
				if string(body) != want {
					t.Errorf("request is %s, want %s", body, want)
				}
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			model := Model{URL: srv.URL, ID: "jev"}
			got, err := model.Asker("secret-key")(context.Background(), []Question{{Statement: "S", TrueWhen: "T", FalseWhen: "F"}, {Statement: "U"}}, "code")
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if want := model.Host() + tt.err; tt.err == "" && err != nil || tt.err != "" && (err == nil || err.Error() != want) {
				t.Errorf("got error %v, want %q", err, want)
			}
		})
	}
}

// TestNoKey checks that a server without a key gets no header for it, and that
// its error message is printed unchanged.
func TestNoKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Error("the request has a key")
		}
		w.WriteHeader(404)
		io.WriteString(w, `{"error": "no model"}`)
	}))
	defer srv.Close()
	_, err := Model{URL: srv.URL, ID: "m"}.Asker("")(context.Background(), []Question{{}}, "code")
	if err == nil || !strings.HasSuffix(err.Error(), " answered 404 Not Found: no model") {
		t.Errorf("got error %v", err)
	}
}

// TestModels checks which models are valid, and that a key goes only to its own
// server.
func TestModels(t *testing.T) {
	negative := -1.0
	for _, tt := range []struct {
		model Model
		// want is the variable with the key, or the error.
		want string
	}{
		{Model{URL: "https://openrouter.ai/api/v1/decisions", ID: "m"}, "OPENROUTER_API_KEY"},
		{Model{URL: "http://localhost:11434/v1/systemone", ID: "m"}, ""},
		{Model{URL: "https://openrouter.ai.example.com/x", ID: "m"}, ""},
		{Model{URL: "https://openrouter.ai@example.com/x", ID: "m"}, ""},
		{Model{URL: "http://openrouter.ai/x", ID: "m"}, "without encryption"},
		{Model{URL: "openrouter.ai/x", ID: "m"}, "does not start with https://"},
		{Model{URL: "https://example.com"}, "needs url and id"},
		{Model{URL: "https://example.com", ID: "m", API: "x"}, `unknown api "x": use gemini, systemone`},
		{Model{URL: "https://example.com", ID: "m", Price: &negative}, "is negative"},
	} {
		got := tt.model.KeyVar()
		if err := tt.model.Validate(); err != nil {
			got = err.Error()
			if tt.want != "" && strings.Contains(got, tt.want) {
				continue
			}
		}
		if got != tt.want {
			t.Errorf("%+v: got %q, want %q", tt.model, got, tt.want)
		}
	}
}

// TestAPI checks that the host decides the API, unless the model names one.
func TestAPI(t *testing.T) {
	const google = "https://generativelanguage.googleapis.com/v1beta/decisions"
	for _, tt := range []struct{ url, api, want string }{
		{google, "", "gemini"},
		{"https://openrouter.ai/api/v1/systemone", "", "systemone"},
		{"https://example.com/x", "", "systemone"},
		{"https://example.com/x", "gemini", "gemini"},
		{google, "systemone", "systemone"},
	} {
		if got := (Model{URL: tt.url, API: tt.api}).api(); got != tt.want {
			t.Errorf("%s with api %q: got %s, want %s", tt.url, tt.api, got, tt.want)
		}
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
		{400, `{"error": {"code": 400, "message": "too long"}}`, "a.go:3:1: HOST answered 400 Bad Request: too long"},
		{422, "", "a.go:3:1: HOST answered 422 Unprocessable Entity"},
		{400, badKey, "HOST answered 400 Bad Request: bad"},
		{403, "", "HOST answered 403 Forbidden"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tt.status)
			io.WriteString(w, tt.body)
		}))
		model := Model{URL: srv.URL, ID: "m", API: "gemini"}
		at := vibekill.Pos{File: "a.go", Line: 3, Column: 1}
		_, err := Ask(context.Background(), model.Asker("key"), Requests([]Case{{Subject: Subject{Pos: at}}}))
		srv.Close()
		want := strings.Replace(tt.want, "HOST", model.Host(), 1)
		if err == nil || err.Error() != want {
			t.Errorf("got error %v, want %q", err, want)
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
