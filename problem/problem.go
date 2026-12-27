// Package problem writes a refusal as the RFC 9457 problem that [mayi] defines for its
// reason, so that every product refuses a request the same way.
//
// [mayi]: https://github.com/shutthegoatup/mayi
package problem

import (
	"encoding/json"
	"net/http"

	"github.com/shutthegoatup/billing/entitlement"
)

func typeOf(r entitlement.Reason) string {
	switch r {
	case entitlement.ReasonStanding, entitlement.ReasonEntitlement, entitlement.ReasonQuota:
		return "https://shutthegoatup.com/mayi/problems/" + string(r)
	}
	return "about:blank"
}

func titleOf(r entitlement.Reason) string {
	switch r {
	case entitlement.ReasonStanding:
		return "Billing standing does not allow this"
	case entitlement.ReasonEntitlement:
		return "Not included in the plan"
	case entitlement.ReasonQuota:
		return "Limit reached"
	}
	return http.StatusText(http.StatusForbidden)
}

// Problem is a denial as a client is sent it: the value encoding/json writes, and the
// handler that answers a request with it.
type Problem struct {
	Denial *entitlement.Denial
}

// MarshalJSON returns the problem for the denial's reason: its type and title, status 403,
// the Detail, and the facts in a member named after the reason. A plain refusal is an
// about:blank problem, and a nil Denial is null.
func (p Problem) MarshalJSON() ([]byte, error) {
	d := p.Denial
	if d == nil {
		return []byte("null"), nil
	}
	type standing struct {
		Stage string `json:"stage"`
	}
	type feature struct {
		Feature string `json:"feature"`
	}
	type quota struct {
		Name      string `json:"name"`
		Used      int64  `json:"used"`
		HardLimit int64  `json:"hardLimit"`
	}
	body := struct {
		Type        string    `json:"type"`
		Title       string    `json:"title"`
		Status      int       `json:"status"`
		Detail      string    `json:"detail,omitempty"`
		Standing    *standing `json:"standing,omitempty"`
		Entitlement *feature  `json:"entitlement,omitempty"`
		Quota       *quota    `json:"quota,omitempty"`
	}{Type: typeOf(d.Reason()), Title: titleOf(d.Reason()), Status: http.StatusForbidden, Detail: d.Detail}
	switch d.Reason() {
	case entitlement.ReasonStanding:
		body.Standing = &standing{d.Stage()}
	case entitlement.ReasonEntitlement:
		body.Entitlement = &feature{d.Feature()}
	case entitlement.ReasonQuota:
		name, limit, used := d.Limit()
		body.Quota = &quota{name, used, limit}
	}
	return json.Marshal(body)
}

// ServeHTTP writes the problem as an application/problem+json response.
func (p Problem) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	body, err := json.Marshal(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write(body)
}
