// This file defines the decision models and sends the requests to their servers.
// Each API has a file of its own.

package decision

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AskFunc answers whether the statement of each question is true for text.
type AskFunc func(ctx context.Context, questions []Question, text string) (Answer, error)

// Answer is the answer of an AskFunc. With ErrRefused, only Tokens can be set.
type Answer struct {
	// Verdicts holds the verdict on each question, in their order.
	Verdicts []Verdict
	// Tokens is the number of input tokens that the server counted, or 0 if it
	// did not say.
	Tokens int
	// Cost is the price of the request in US dollars, or nil if the server did not
	// say.
	Cost *float64
}

// Verdict is the answer to one question.
type Verdict struct {
	// Probability says how likely the statement is true, from 0 to 1.
	Probability float64
	// Refused is whether the model did not answer this question.
	Refused bool
}

// ErrRateLimit is the error of an AskFunc when the server refuses requests
// because there were too many.
var ErrRateLimit = errors.New("the rate limit of the model is reached")

// ErrRefused is the error of an AskFunc when the server does not answer
// questions about the text, such as when a safety filter blocks it.
var ErrRefused = errors.New("the model refused to answer")

// textError is an error about one text, which other requests may not have.
type textError struct{ error }

// api is how a server expects requests and answers them.
type api struct {
	setKey  func(h http.Header, key string)
	request func(id string, questions []Question, text string) any
	answer  func(body []byte) response
	tokens  func(bytes int) int
}

var apis = map[string]api{"gemini": gemini, "systemone": systemOne}

// defaultAPI is the API of a server that is not in servers. Most of them offer it.
const defaultAPI = "systemone"

// server is what vibekill knows about a server from its address.
type server struct{ api, keyVar string }

// servers holds the known servers by host. A config file cannot change which key
// a server gets, because the file of a repository could then send a key to any
// server.
var servers = map[string]server{
	"generativelanguage.googleapis.com": {"gemini", "GEMINI_API_KEY"},
	"api.typesafe.ai":                   {"systemone", "TYPESAFE_API_KEY"},
	"openrouter.ai":                     {"systemone", "OPENROUTER_API_KEY"},
}

// Model is a decision model on a server, as it is written in the config file.
type Model struct {
	// Name is the name that the user gave the model, such as openrouter-jev.
	Name string `yaml:"-"`
	// URL is the address that the questions are sent to.
	URL string `yaml:"url"`
	// ID is the name of the model on the server, such as typesafe/jev-1.16.
	ID string `yaml:"id"`
	// API is the name of the API that the server offers. If it is empty, the host
	// in URL decides, and an unknown host means systemone.
	API string `yaml:"api"`
	// Price is the price of a million input tokens in US dollars, or nil if it is
	// not known.
	Price *float64 `yaml:"price"`
}

// Validate returns an error if a field is missing or wrong. It does not find out
// whether the server has the model.
func (m Model) Validate() error {
	if m.URL == "" || m.ID == "" {
		return errors.New("a model needs url and id")
	}
	u, err := url.Parse(m.URL)
	if err != nil {
		return err
	}
	if u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("url %q does not start with https:// or http:// and a host", m.URL)
	}
	if u.Scheme == "http" && servers[u.Host].keyVar != "" {
		return fmt.Errorf("url %q would send the API key without encryption: use https", m.URL)
	}
	if _, ok := apis[m.api()]; !ok {
		return fmt.Errorf("unknown api %q: use %s", m.API, strings.Join(slices.Sorted(maps.Keys(apis)), ", "))
	}
	if m.Price != nil && !(*m.Price >= 0) {
		return fmt.Errorf("price %v is negative", *m.Price)
	}
	return nil
}

func (m Model) api() string { return cmp.Or(m.API, servers[m.Host()].api, defaultAPI) }

// Host returns the server of the model, which receives the code.
func (m Model) Host() string {
	u, err := url.Parse(m.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// KeyVar returns the environment variable with the API key for the server. It is
// empty for a server that vibekill does not know, which gets no key.
func (m Model) KeyVar() string { return servers[m.Host()].keyVar }

// String describes the model and says where the code goes.
func (m Model) String() string { return fmt.Sprintf("%s (%s at %s)", m.Name, m.ID, m.Host()) }

// Estimate returns about how many tokens the model would read to answer the
// requests, so that the user can see the cost before anything is sent.
func (m Model) Estimate(requests []Request) int {
	total := 0
	for _, r := range requests {
		bytes := len(r[0].Text)
		for _, c := range r {
			q := c.Question
			bytes += len(q.Statement) + len(q.TrueWhen) + len(q.FalseWhen)
		}
		total += apis[m.api()].tokens(bytes)
	}
	return total
}

// response is what the body of a response says. The zero value says nothing. If
// an answer is missing, the verdicts end before it.
type response struct {
	verdicts []Verdict
	refused  bool
	badKey   bool
	message  string
	tokens   int
	cost     *float64
}

// Asker returns a function that asks m with an API key, which can be empty if
// KeyVar is. A request that fails is
// sent once more after a short wait, unless the server says that the request
// itself is wrong. No error contains the key.
func (m Model) Asker(key string) AskFunc {
	return newSender(m, key).ask
}

// maxWait is the longest wait before a request is sent again.
const maxWait = 30 * time.Second

// sender sends the requests to the server of a model.
type sender struct {
	model  Model
	api    api
	key    string
	client *http.Client
	wait   time.Duration
}

func newSender(m Model, key string) sender {
	return sender{
		model: m,
		api:   apis[m.api()],
		key:   key,
		wait:  2 * time.Second,
		client: &http.Client{
			Timeout: time.Minute,
			// A redirect would send the key to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (s sender) ask(ctx context.Context, questions []Question, text string) (Answer, error) {
	body, err := json.Marshal(s.api.request(s.model.ID, questions, text))
	if err != nil {
		return Answer{}, err
	}
	a, wait, err := s.send(ctx, body, len(questions))
	if err == nil || wait == 0 {
		return a, err
	}
	select {
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	case <-time.After(wait):
	}
	a, _, err = s.send(ctx, body, len(questions))
	return a, err
}

func (s sender) send(ctx context.Context, body []byte, questions int) (Answer, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.model.URL, bytes.NewReader(body))
	if err != nil {
		return Answer{}, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.key != "" {
		s.api.setKey(req.Header, s.key)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return Answer{}, s.wait, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Answer{}, s.wait, err
	}
	r := s.api.answer(data)
	switch {
	case r.refused:
		return Answer{Tokens: r.tokens}, 0, ErrRefused
	case resp.StatusCode == http.StatusTooManyRequests:
		return Answer{}, s.retryAfter(resp), ErrRateLimit
	case resp.StatusCode != http.StatusOK:
		err := fmt.Errorf("%s answered %s", s.model.Host(), resp.Status)
		if r.message != "" {
			message := r.message
			if s.key != "" {
				message = strings.ReplaceAll(message, s.key, "[key]")
			}
			err = fmt.Errorf("%w: %s", err, message)
		}
		if resp.StatusCode >= 500 {
			return Answer{}, s.wait, err
		}
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
			if !r.badKey {
				err = textError{err}
			}
		}
		return Answer{}, 0, err
	case len(r.verdicts) != questions:
		return Answer{}, 0, textError{fmt.Errorf("an answer of %s has no probability", s.model.Host())}
	}
	return Answer{Verdicts: r.verdicts, Tokens: r.tokens, Cost: r.cost}, 0, nil
}

func (s sender) retryAfter(resp *http.Response) time.Duration {
	n, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || n <= 0 {
		return s.wait
	}
	return min(time.Duration(n)*time.Second, maxWait)
}
