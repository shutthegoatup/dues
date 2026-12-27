package transport_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/shutthegoatup/billing/internal/transport"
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
