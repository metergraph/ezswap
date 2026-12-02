// Package judge asks a decision model whether two free-text replies say the
// same thing: the same facts, commitments and next steps, whatever the
// wording. The map uses it for parts whose answers are not JSON, where
// comparing fields is not possible.
//
// Each pair is asked twice, once in each order, because judges lean towards
// one position. The choices carry opaque names (L1, L2) rather than "same"
// and "different", since decision models have been reported to follow an
// option's name over its description. The request and both replies leave the
// machine: they go to the AI Gateway, which passes them to the judge's
// provider, asked not to retain them.
package judge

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
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultModel is the decision model that judges.
	DefaultModel = "typesafe-ai/jev"
	// DefaultURL is the AI Gateway, which serves decision models.
	DefaultURL = "https://ai-gateway.vercel.sh/v1"
	// KeyEnv holds the AI Gateway key.
	KeyEnv        = "AI_GATEWAY_API_KEY"
	decisionsPath = "/decisions"
	// Each text is cut to this many characters so a pair fits the judge's
	// context (32k tokens) with room to spare.
	maxText    = 12000
	maxBody    = 1 << 20
	timeout    = 60 * time.Second
	retries    = 3
	sameValue  = "L1"
	diffValue  = "L2"
	concurrent = 8
)

// Standard is what the judge is asked: when two replies count as the same.
type Standard struct {
	// "strict", "outcome", or "custom" for a question the user wrote.
	Name string
	// The question in a sentence, as the result file records it.
	Question string
	// The two choices the judge picks between, and what it is told to
	// ignore.
	same, different, ignore string
}

// Strict asks for the same facts, commitments and next steps. It is the
// standard for a map's free-text parts, where a reply is the whole output.
var Strict = Standard{
	Name:      "strict",
	Question:  "Do the two replies give the customer the same facts, commitments and next steps? Wording, tone, greetings, sign-offs and length do not matter.",
	same:      "The two replies give the customer the same facts, commitments and next steps.",
	different: "The two replies differ in a fact, a commitment, a promised action, or what the customer is asked to do.",
	ignore:    "Wording, tone, greetings, sign-offs and length do not matter.",
}

// Outcome asks only whether the replies report the same outcome. It is the
// standard for an agent's final answer, which closes with offers and
// suggestions that vary from run to run of one model.
var Outcome = Standard{
	Name:      "outcome",
	Question:  "Do the two replies tell the user the same outcome: what was done, what was decided and what was found? Offers of more help, suggested next steps, wording, tone and length do not matter.",
	same:      "The two replies report the same actions taken, the same decisions and the same findings.",
	different: "The two replies differ in an action taken, a decision, or a fact the user would act on.",
	ignore:    "Offers of more help, suggested or optional next steps, how much detail is given, wording, tone, greetings, sign-offs and length do not matter.",
}

// Question is the strict standard's question, the one a map records.
var Question = Strict.Question

// StandardFor is the standard a setting names: "" is the fallback, "strict"
// and "outcome" are the built-in ones, and any other text is the user's own
// description of when two replies count as the same.
func StandardFor(setting string, fallback Standard) Standard {
	text := strings.TrimSpace(setting)
	switch strings.ToLower(text) {
	case "":
		return fallback
	case Strict.Name:
		return Strict
	case Outcome.Name:
		return Outcome
	}
	return Standard{
		Name: "custom", Question: text,
		same:      "By this standard the two replies are the same: " + text,
		different: "By this standard the two replies differ: " + text,
		ignore:    "Judge only by this standard: " + text,
	}
}

func (s Standard) questions() []question {
	if s.Question == "" {
		s = Strict
	}
	return []question{{
		Type: "choice", Name: "same",
		Instructions: "Compare Reply 1 and Reply 2 as answers to the request. " + s.ignore,
		Choices:      []choice{{sameValue, s.same}, {diffValue, s.different}},
	}}
}

// Pair is two replies to one request.
type Pair struct {
	// Request is the instructions and messages the replies answer.
	Request string
	A, B    string
}

// Verdict is the judge's answer for one pair.
type Verdict struct {
	// The mean probability, over both orders, that the replies differ.
	PDifferent float64
	// The two orders disagreed on which side of one half they fall.
	Unsure  bool
	CostUSD float64
	// Set when the judge could not be asked; the rest is then zero.
	Err error
}

// Different is the verdict the map counts.
func (v Verdict) Different() bool { return v.PDifferent > 0.5 }

type Options struct {
	// Default DefaultURL.
	BaseURL string
	// Default DefaultModel.
	Model  string
	APIKey string
	// What counts as the same. The zero value is Strict.
	Standard Standard
	// Nil: a client with a 60 second timeout.
	Client *http.Client
	// Calls in flight at once. Default 8.
	Concurrency int
	// Called after each pair, from any goroutine.
	OnProgress func(done, total int)
}

// Judge asks about every pair and returns the verdicts in order. A pair the
// judge could not be asked about carries the error; the others are kept.
func Judge(ctx context.Context, pairs []Pair, options Options) []Verdict {
	verdicts := make([]Verdict, len(pairs))
	workers := options.Concurrency
	if workers <= 0 {
		workers = concurrent
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				verdicts[i] = judgeOne(ctx, pairs[i], options)
				if options.OnProgress != nil {
					mu.Lock()
					done++
					n := done
					mu.Unlock()
					options.OnProgress(n, len(pairs))
				}
			}
		}()
	}
	for i := range pairs {
		if ctx.Err() != nil {
			verdicts[i] = Verdict{Err: ctx.Err()}
			continue
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return verdicts
}

func judgeOne(ctx context.Context, pair Pair, options Options) Verdict {
	// A reply with no text differs from one with text; the judge is not asked.
	if a, b := strings.TrimSpace(pair.A), strings.TrimSpace(pair.B); a == "" || b == "" {
		if a == b {
			return Verdict{PDifferent: 0}
		}
		return Verdict{PDifferent: 1}
	}
	ab, costAB, err := ask(ctx, input(pair.Request, pair.A, pair.B), options)
	if err != nil {
		return Verdict{Err: err}
	}
	ba, costBA, err := ask(ctx, input(pair.Request, pair.B, pair.A), options)
	if err != nil {
		return Verdict{Err: err}
	}
	return Verdict{PDifferent: (ab + ba) / 2, Unsure: (ab > 0.5) != (ba > 0.5), CostUSD: costAB + costBA}
}

func input(request, first, second string) string {
	return "The request:\n" + cut(request) + "\n\nReply 1:\n" + cut(first) + "\n\nReply 2:\n" + cut(second)
}

// cut shortens a text to maxText characters, on a character boundary.
func cut(text string) string {
	if utf8.RuneCountInString(text) <= maxText {
		return text
	}
	n := 0
	for i := range text {
		if n == maxText {
			return text[:i] + " [cut]"
		}
		n++
	}
	return text
}

type question struct {
	Type         string   `json:"type"`
	Name         string   `json:"name"`
	Instructions string   `json:"instructions"`
	Choices      []choice `json:"choices"`
}

type choice struct {
	Value       string `json:"value"`
	Description string `json:"description"`
}

type answer struct {
	Answers []struct {
		Type          string `json:"type"`
		Name          string `json:"name"`
		Probabilities []struct {
			Value       string  `json:"value"`
			Probability float64 `json:"probability"`
		} `json:"probabilities"`
	} `json:"answers"`
	ProviderMetadata struct {
		Gateway struct {
			Cost string `json:"cost"`
		} `json:"gateway"`
	} `json:"provider_metadata"`
}

// ask returns the probability that Reply 1 and Reply 2 differ, and the cost.
func ask(ctx context.Context, text string, options Options) (float64, float64, error) {
	base := strings.TrimRight(options.BaseURL, "/")
	if base == "" {
		base = DefaultURL
	}
	model := options.Model
	if model == "" {
		model = DefaultModel
	}
	client := options.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	body, _ := json.Marshal(map[string]any{
		"model": model, "input": text, "questions": options.Standard.questions(),
		"providerOptions": map[string]any{"gateway": map[string]any{"zeroDataRetention": true}},
	})
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, 0, ctx.Err()
			case <-time.After(time.Duration(1<<(attempt-1)) * time.Second):
			}
		}
		p, cost, retry, err := askOnce(ctx, client, base, options.APIKey, body)
		if err == nil {
			return p, cost, nil
		}
		lastErr = err
		if !retry {
			break
		}
	}
	return 0, 0, lastErr
}

func askOnce(ctx context.Context, client *http.Client, base, key string, body []byte) (float64, float64, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+decisionsPath, bytes.NewReader(body))
	if err != nil {
		return 0, 0, false, errors.New("the judge's address is not a URL")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "ezswap")
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return 0, 0, false, ctx.Err()
		}
		return 0, 0, true, errors.New("the judge did not answer")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	response.Body.Close()
	if err != nil {
		return 0, 0, true, errors.New("the judge's answer was cut off")
	}
	if response.StatusCode != http.StatusOK {
		retry := response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500
		return 0, 0, retry, fmt.Errorf("the judge answered HTTP %d%s", response.StatusCode, gatewayMessage(data))
	}
	var decoded answer
	if json.Unmarshal(data, &decoded) != nil || len(decoded.Answers) == 0 {
		return 0, 0, false, errors.New("the judge's answer was not in the expected shape")
	}
	p, found := -1.0, false
	for _, a := range decoded.Answers[0].Probabilities {
		if a.Value == diffValue {
			p, found = a.Probability, true
		}
	}
	if !found || p < 0 || p > 1 {
		return 0, 0, false, errors.New("the judge's answer had no probability for the choices")
	}
	cost, _ := strconv.ParseFloat(decoded.ProviderMetadata.Gateway.Cost, 64)
	return p, cost, false, nil
}

// gatewayMessage is the gateway's own error message, if it sent one.
func gatewayMessage(data []byte) string {
	var e struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) != nil {
		return ""
	}
	message := e.Error.Message
	if message == "" {
		message = e.Message
	}
	if message == "" {
		return ""
	}
	if utf8.RuneCountInString(message) > 200 {
		message = string([]rune(message)[:200])
	}
	return ": " + message
}
