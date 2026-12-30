package transport_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/shutthegoatup/dues/internal/transport"
)

func TestPlainHTTPIsOnlyForThisMachine(t *testing.T) {
	for base, ok := range map[string]bool{
		"https://checkout-test.adyen.com/v72": true,
		"http://127.0.0.1:8080":               true,
		"http://localhost":                    true,
		"http://[::1]:1":                      true,
		"http://checkout-test.adyen.com":      false,
		"http://10.0.0.1":                     false,
		"ftp://127.0.0.1":                     false,
		"://":                                 false,
	} {
		if err := transport.CheckBaseURL(base); (err == nil) != ok {
			t.Errorf("CheckBaseURL(%q) = %v", base, err)
		}
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAnUnansweredRequestIsItsOwnProviders(t *testing.T) {
	down := &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection reset")
	})}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://127.0.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, repeatable := range []bool{true, false} {
		_, err := transport.Do("stripe", down, req, repeatable)
		if got := transport.Unanswered("stripe", err); err == nil || got != repeatable {
			t.Errorf("repeatable %v: Unanswered(stripe, %v) = %v", repeatable, err, got)
		}
		if transport.Unanswered("adyen", err) {
			t.Errorf("repeatable %v: Unanswered(adyen, %v) = true", repeatable, err)
		}
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	var forwarded string
	hc := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "provider.example" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {"https://other.example/"}},
				Body:       http.NoBody,
				Request:    r,
			}, nil
		}
		forwarded = r.Header.Get("X-API-Key")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       http.NoBody,
			Request:    r,
		}, nil
	})}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://provider.example/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "secret")
	resp, err := transport.Do("adyen", hc, req, true)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusFound {
		t.Errorf("status = %d, want %d", resp.Status, http.StatusFound)
	}
	if forwarded != "" {
		t.Errorf("redirect forwarded X-API-Key %q", forwarded)
	}
}
