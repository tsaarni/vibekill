// This file defines the adapter for the providers of decision models, and
// sends the requests to them. Each provider has a file of its own.

package decide

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Model answers whether the statement of each question is true for text.
type Model func(ctx context.Context, questions []Question, text string) (Answer, error)

// Answer is the answer of a Model. With ErrRefused, only Tokens can be set.
type Answer struct {
	// Probabilities says for each question how likely its statement is true,
	// from 0 to 1.
	Probabilities []float64
	// Tokens is the number of input tokens that the provider counted, or 0 if it
	// did not say.
	Tokens int
}

// ErrRateLimit is the error of a Model when the provider refuses requests
// because there were too many.
var ErrRateLimit = errors.New("the rate limit of the model is reached")

// ErrRefused is the error of a Model when the provider does not answer
// questions about the text, such as when a safety filter blocks it.
var ErrRefused = errors.New("the model refused to answer")

// textError is an error about one text, which other requests may not have.
type textError struct{ error }

// Provider adapts the API of one provider. It says what a request contains
// and how to read an answer, and Model does the rest.
type Provider struct {
	// Name is the name of the provider in messages, such as Gemini.
	Name string
	// KeyVar is the environment variable with the API key.
	KeyVar string
	// ModelName is the name of the model in the API.
	ModelName string
	// Price is the price of a million input tokens in US dollars in the paid
	// tier. Output has no price, because the answers have no output tokens.
	Price float64

	url     string
	setKey  func(h http.Header, key string)
	request func(questions []Question, text string) any
	answer  func(body []byte) response
	tokens  func(bytes int) int
}

// Estimate returns about how many tokens the model would read to answer the
// requests, so that the user can see the cost before anything is sent.
func (p Provider) Estimate(requests []Request) int {
	total := 0
	for _, r := range requests {
		bytes := len(r[0].Text)
		for _, c := range r {
			q := c.Question
			bytes += len(q.Statement) + len(q.TrueWhen) + len(q.FalseWhen)
		}
		total += p.tokens(bytes)
	}
	return total
}

// response is what the body of a response says. The zero value says nothing. If
// an answer is missing, the probabilities end before it.
type response struct {
	probabilities []float64
	refused       bool
	badKey        bool
	message       string
	tokens        int
}

// Model returns the model of p, used with an API key. A request that fails is
// sent once more after a short wait, unless the server says that the request
// itself is wrong. No error contains the key.
func (p Provider) Model(key string) Model {
	return newSender(p, key).ask
}

// maxWait is the longest wait before a request is sent again.
const maxWait = 30 * time.Second

// sender sends the requests to a provider.
type sender struct {
	provider Provider
	key      string
	client   *http.Client
	wait     time.Duration
}

func newSender(p Provider, key string) sender {
	return sender{
		provider: p,
		key:      key,
		wait:     2 * time.Second,
		client: &http.Client{
			Timeout: time.Minute,
			// A redirect would send the key to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (s sender) ask(ctx context.Context, questions []Question, text string) (Answer, error) {
	body, err := json.Marshal(s.provider.request(questions, text))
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.provider.url, bytes.NewReader(body))
	if err != nil {
		return Answer{}, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	s.provider.setKey(req.Header, s.key)
	resp, err := s.client.Do(req)
	if err != nil {
		return Answer{}, s.wait, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Answer{}, s.wait, err
	}
	r := s.provider.answer(data)
	switch {
	case r.refused:
		return Answer{Tokens: r.tokens}, 0, ErrRefused
	case resp.StatusCode == http.StatusTooManyRequests:
		return Answer{}, s.retryAfter(resp), ErrRateLimit
	case resp.StatusCode != http.StatusOK:
		err := fmt.Errorf("%s answered %s", s.provider.Name, resp.Status)
		if r.message != "" {
			err = fmt.Errorf("%w: %s", err, strings.ReplaceAll(r.message, s.key, "[key]"))
		}
		if resp.StatusCode >= 500 {
			return Answer{}, s.wait, err
		}
		if resp.StatusCode == http.StatusBadRequest && !r.badKey {
			err = textError{err}
		}
		return Answer{}, 0, err
	case len(r.probabilities) != questions:
		return Answer{}, 0, textError{fmt.Errorf("an answer of %s has no probability", s.provider.Name)}
	}
	return Answer{Probabilities: r.probabilities, Tokens: r.tokens}, 0, nil
}

func (s sender) retryAfter(resp *http.Response) time.Duration {
	n, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || n <= 0 {
		return s.wait
	}
	return min(time.Duration(n)*time.Second, maxWait)
}
