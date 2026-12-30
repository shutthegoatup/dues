// Package transport sends the provider clients' HTTP requests, and tells an answer from a
// request that got none.
package transport

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// MaxBody is how much of a response's body is read. What follows it is dropped.
const MaxBody = 4 << 20

var defaultClient = &http.Client{Timeout: 30 * time.Second}

// Response is a provider's answer, whatever its status.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Do sends req with hc, or with a client that has a 30 second timeout if hc is nil.
// Repeatable is whether the provider does the request at most once however often it is
// sent, and [Unanswered] reports an error of Do's only for one that is.
func Do(provider string, hc *http.Client, req *http.Request, repeatable bool) (Response, error) {
	if hc == nil {
		hc = defaultClient
	}
	client := *hc
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req) //nolint:gosec // The host sets the base URL, and CheckBaseURL limits it.
	if err != nil {
		return Response{}, unanswered(provider, repeatable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	if err != nil {
		return Response{}, unanswered(provider, repeatable, fmt.Errorf("reading response: %w", err))
	}
	return Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

// noAnswer is a request that failed before the provider answered it, so it may have been
// done.
type noAnswer struct {
	provider string
	err      error
}

func (e *noAnswer) Error() string { return e.err.Error() }
func (e *noAnswer) Unwrap() error { return e.err }

func unanswered(provider string, repeatable bool, err error) error {
	if _, bad := errors.AsType[*tls.CertificateVerificationError](err); bad || !repeatable {
		return err
	}
	return &noAnswer{provider, err}
}

// Unanswered reports whether err is a repeatable request that got no answer from provider,
// so that sending it again is safe and may succeed. A certificate that does not verify is
// not one: it will not verify next time either.
func Unanswered(provider string, err error) bool {
	e, ok := errors.AsType[*noAnswer](err)
	return ok && e.provider == provider
}

// CheckBaseURL allows plain HTTP only to this machine, such as to a mock of the provider,
// since a secret key travels in every request.
func CheckBaseURL(base string) error {
	u, err := url.Parse(base)
	if err == nil && (u.Scheme == "https" || u.Scheme == "http" && isLoopback(u.Hostname())) {
		return nil
	}
	return fmt.Errorf("BaseURL %q is not https, or http to this machine", base)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
