package adyen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/shutthegoatup/billing/internal/transport"
)

// APIVersion is the Checkout API version every request uses.
const APIVersion = "v72"

// TestURL is the Checkout API of Adyen's test environment.
const TestURL = "https://checkout-test.adyen.com/" + APIVersion

// LiveURL is the live Checkout API of the company account with the given prefix, which the
// live Customer Area shows under Developers > API URLs.
func LiveURL(prefix string) string {
	return "https://" + prefix + "-checkout-live.adyenpayments.com/checkout/" + APIVersion
}

const maxIdempotencyKey = 64

const provider = "adyen"

// Client calls Adyen's Checkout API for one merchant account. Its zero value is not
// usable: set APIKey, MerchantAccount and BaseURL. It is safe for concurrent use.
//
// It does not retry. [Retryable] says whether a failed call may be made again, with the same
// idempotency key. Adyen keeps a key's answer for at least seven days, a failure included,
// so a new attempt, such as charging again a day after a refusal, needs a new key.
type Client struct {
	APIKey          string
	MerchantAccount string
	// BaseURL is [TestURL] or a [LiveURL]. It has no default, so that a client configured
	// for one environment is never pointed at the other by omission.
	BaseURL string
	// HTTPClient defaults to a client with a 30 second timeout.
	HTTPClient *http.Client
}

// Error is a response from Adyen that was not a success.
type Error struct {
	HTTPStatus   int    `json:"status"`
	Code         string `json:"errorCode"`
	Type         string `json:"errorType"`
	Message      string `json:"message"`
	PSPReference string `json:"pspReference"`

	transient bool
}

// Error is the status, Adyen's code and its message.
func (e *Error) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.HTTPStatus)
	}
	if e.Code != "" {
		return fmt.Sprintf("adyen: %d %s: %s", e.HTTPStatus, e.Code, msg)
	}
	return fmt.Sprintf("adyen: %d: %s", e.HTTPStatus, msg)
}

// Retryable reports whether sending the same request again, with the same idempotency key,
// may succeed with nothing else changed, and do it only once.
//
// For an answer from Adyen, its transient-error header decides: Adyen stores any other
// failure as the key's final answer, and does not ask for a retry. No answer at all,
// including from a request whose context ended, is retryable when sending it twice does
// no more than once: a read, a delete, or a change with an idempotency key. A request that
// cannot reach Adyen as configured, such as to a certificate that does not verify, is not.
// A [*Refusal] is an answer, not a failure to get one: charging again is a new attempt.
func Retryable(err error) bool {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.transient
	}
	return transport.Unanswered(provider, err)
}

var (
	errNoAPIKey          = errors.New("adyen: no API key")
	errNoMerchantAccount = errors.New("adyen: no merchant account")
	errNoBaseURL         = errors.New("adyen: no BaseURL: use TestURL or LiveURL")
)

// call is one request to Adyen.
type call struct {
	method, path   string
	query          url.Values
	body           any
	idempotencyKey string
}

func (c *Client) do(ctx context.Context, r call, out any) error {
	switch {
	case c.APIKey == "":
		return errNoAPIKey
	case c.MerchantAccount == "":
		return errNoMerchantAccount
	case c.BaseURL == "":
		return errNoBaseURL
	case len(r.idempotencyKey) > maxIdempotencyKey:
		return fmt.Errorf("adyen: idempotency key is %d bytes, more than %d", len(r.idempotencyKey), maxIdempotencyKey)
	}
	if err := transport.CheckBaseURL(c.BaseURL); err != nil {
		return fmt.Errorf("adyen: %w", err)
	}
	repeatable := r.method != http.MethodPost || r.idempotencyKey != ""
	target := c.BaseURL + r.path
	if len(r.query) > 0 {
		target += "?" + r.query.Encode()
	}
	var body io.Reader
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			return fmt.Errorf("adyen: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, target, body)
	if err != nil {
		return fmt.Errorf("adyen: %w", err)
	}
	req.Header.Set("X-API-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", r.idempotencyKey)
	}

	resp, err := transport.Do(provider, c.HTTPClient, req, repeatable)
	if err != nil {
		return fmt.Errorf("adyen: %s %s: %w", r.method, r.path, err)
	}
	if resp.Status >= 300 {
		var e Error
		_ = json.Unmarshal(resp.Body, &e)
		e.HTTPStatus = resp.Status
		e.transient = resp.Header.Get("Transient-Error") == "true"
		return &e
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("adyen: %s %s: decoding response: %w", r.method, r.path, err)
	}
	return nil
}
