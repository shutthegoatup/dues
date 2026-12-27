package stripe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/shutthegoatup/billing/internal/transport"
)

// APIVersion is the Stripe API version every request is pinned to. Webhook endpoints
// should be created with the same version; [Event.Subscription] reads the shapes of both
// sides of the 2025-03-31.basil change, so an older endpoint still decodes.
const APIVersion = "2025-08-27.basil"

const provider = "stripe"

// Client calls Stripe Billing with one secret key. Its zero value is not usable: set
// APIKey. It is safe for concurrent use.
//
// It does not retry. [Retryable] says whether a failed call may be made again, with the same
// idempotency key. Stripe keeps a key's answer for at least a day, including a failure once
// the request had begun, such as a declined card, so a different request needs a new key.
// A key expires: a host must record what it created, not rely on the key to find it again.
type Client struct {
	APIKey string
	// BaseURL defaults to https://api.stripe.com.
	BaseURL string
	// Version defaults to [APIVersion].
	Version string
	// HTTPClient defaults to a client with a 30 second timeout.
	HTTPClient *http.Client
}

// Error is a response from Stripe that was not a success.
type Error struct {
	HTTPStatus int    `json:"-"`
	Type       string `json:"type"`
	Code       string `json:"code"`
	Param      string `json:"param"`
	Message    string `json:"message"`
	RequestID  string `json:"-"`

	shouldRetry string
	repeatable  bool
}

// Error is the status, Stripe's code and its message.
func (e *Error) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.HTTPStatus)
	}
	if e.Code != "" {
		return fmt.Sprintf("stripe: %d %s: %s", e.HTTPStatus, e.Code, msg)
	}
	return fmt.Sprintf("stripe: %d: %s", e.HTTPStatus, msg)
}

// ErrNotFound is Stripe saying the object does not exist: errors.Is reports an [*Error] that
// is a 404 as ErrNotFound.
var ErrNotFound = errors.New("stripe: not found")

// Is reports whether e is target, for [ErrNotFound].
func (e *Error) Is(target error) bool {
	return target == ErrNotFound && e.HTTPStatus == http.StatusNotFound
}

// Retryable reports whether sending the same request again, with the same idempotency key,
// may succeed with nothing else changed, and do it only once.
//
// Stripe's Stripe-Should-Retry header decides, when Stripe sends one. Otherwise a conflict
// or a rate limit is retryable, since Stripe did nothing. A fault of Stripe's own, or no
// answer at all, including from a request whose context ended, is retryable when sending
// the request twice does no more than sending it once: a read, a cancel, a change that
// only sets something, or a change with an idempotency key, which Stripe answers with
// its first reply. A change without a key, such as an unkeyed create, may already have
// been made, so it is not. Retry later, with a live context. A request that cannot reach
// Stripe as configured, such as to a certificate that does not verify, is not retryable.
//
// Stripe's own libraries retry a rate limit only when it is a lock timeout, because they
// retry at once; a rate limit is retryable here after backing off.
func Retryable(err error) bool {
	if e, ok := errors.AsType[*Error](err); ok {
		switch e.shouldRetry {
		case "true":
			return true
		case "false":
			return false
		}
		return e.HTTPStatus == http.StatusConflict || e.HTTPStatus == http.StatusTooManyRequests ||
			e.HTTPStatus >= 500 && e.repeatable
	}
	return transport.Unanswered(provider, err)
}

var errNoAPIKey = errors.New("stripe: no API key")

// call is one request to Stripe.
type call struct {
	method, path   string
	form           url.Values
	idempotencyKey string
	// sets is a change that comes out the same however often it is made, such as
	// setting a flag.
	sets bool
}

func (c *Client) do(ctx context.Context, r call, out any) error {
	method, path, form, idempotencyKey := r.method, r.path, r.form, r.idempotencyKey
	if c.APIKey == "" {
		return errNoAPIKey
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.stripe.com"
	}
	if err := transport.CheckBaseURL(base); err != nil {
		return fmt.Errorf("stripe: %w", err)
	}
	repeatable := method != http.MethodPost || idempotencyKey != "" || r.sets
	target := base + path
	var body io.Reader
	if method == http.MethodGet || method == http.MethodDelete {
		if len(form) > 0 {
			target += "?" + form.Encode()
		}
	} else {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("stripe: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	version := c.Version
	if version == "" {
		version = APIVersion
	}
	req.Header.Set("Stripe-Version", version)
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}

	resp, err := transport.Do(provider, c.HTTPClient, req, repeatable)
	if err != nil {
		return fmt.Errorf("stripe: %s %s: %w", method, path, err)
	}
	if resp.Status >= 300 {
		var wrapped struct {
			Error Error `json:"error"`
		}
		_ = json.Unmarshal(resp.Body, &wrapped)
		e := wrapped.Error
		e.HTTPStatus = resp.Status
		e.RequestID = resp.Header.Get("Request-Id")
		e.shouldRetry = resp.Header.Get("Stripe-Should-Retry")
		e.repeatable = repeatable
		return &e
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("stripe: %s %s: decoding response: %w", method, path, err)
	}
	return nil
}

// setMetadata refuses a key with brackets, which would be read as a different field.
func setMetadata(form url.Values, metadata map[string]string) error {
	for k, v := range metadata {
		if k == "" || strings.ContainsAny(k, "[]") {
			return fmt.Errorf("stripe: metadata key %q is empty or has a bracket", k)
		}
		form.Set("metadata["+k+"]", v)
	}
	return nil
}
