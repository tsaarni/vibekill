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

// Model answers whether the statement of q is true for text.
type Model func(ctx context.Context, q Question, text string) (Answer, error)

// Answer is the answer of a Model. With ErrRefused, only Tokens can be set.
type Answer struct {
	// Probability is how likely the statement is true, from 0 to 1.
	Probability float64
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

	// url is where requests are sent.
	url string
	// setKey adds the API key to the headers of a request.
	setKey func(h http.Header, key string)
	// request returns the body of the request that asks q about text, which is
	// sent as JSON.
	request func(q Question, text string) any
	// answer reads the body of a response with any HTTP status.
	answer func(body []byte) response
	// tokens estimates the tokens of a request with this many bytes of question
	// and code.
	tokens func(bytes int) int
}

// Estimate returns about how many input tokens Ask takes for the cases.
func (p Provider) Estimate(cases []Case) int {
	total := 0
	for _, c := range cases {
		q := c.Question
		total += p.tokens(len(c.Text) + len(q.Statement) + len(q.TrueWhen) + len(q.FalseWhen))
	}
	return total
}

// response is what the body of a response says. The zero value says nothing.
type response struct {
	// probability is the answer, or nil if there is none.
	probability *float64
	// refused is whether the provider does not answer about the text.
	refused bool
	// badKey is whether the provider does not accept the API key.
	badKey bool
	// message is the error message, if there is one.
	message string
	tokens  int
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
	// wait is the time before the second try, if the server gives none.
	wait time.Duration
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

func (s sender) ask(ctx context.Context, q Question, text string) (Answer, error) {
	body, err := json.Marshal(s.provider.request(q, text))
	if err != nil {
		return Answer{}, err
	}
	a, wait, err := s.send(ctx, body)
	if err == nil || wait == 0 {
		return a, err
	}
	select {
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	case <-time.After(wait):
	}
	a, _, err = s.send(ctx, body)
	return a, err
}

// send sends one request. If it fails and can be sent again, it returns the
// time to wait before that, and otherwise 0.
func (s sender) send(ctx context.Context, body []byte) (Answer, time.Duration, error) {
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
	case r.probability == nil:
		return Answer{}, 0, textError{fmt.Errorf("the answer of %s has no probability", s.provider.Name)}
	}
	return Answer{Probability: *r.probability, Tokens: r.tokens}, 0, nil
}

// retryAfter returns the wait that the server asks for in seconds, up to
// maxWait, or s.wait if it asks for none.
func (s sender) retryAfter(resp *http.Response) time.Duration {
	n, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || n <= 0 {
		return s.wait
	}
	return min(time.Duration(n)*time.Second, maxWait)
}
