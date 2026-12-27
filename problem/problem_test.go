package problem_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/shutthegoatup/billing/entitlement"
	"github.com/shutthegoatup/billing/problem"
)

func TestADenialIsWrittenAsMayiWritesIt(t *testing.T) {
	// mayi's spec/cases/decide.json, which package entitlement's tests hold.
	file, err := os.ReadFile("../entitlement/testdata/mayi/decide.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Cases []struct {
			Name     string `json:"name"`
			Decision struct {
				Context struct {
					Reason   entitlement.Reason `json:"reason"`
					Standing struct {
						Stage string `json:"stage"`
					} `json:"standing"`
					Entitlement struct {
						Feature string `json:"feature"`
					} `json:"entitlement"`
					Quota struct {
						Name      string `json:"name"`
						Used      int64  `json:"used"`
						HardLimit int64  `json:"hardLimit"`
					} `json:"quota"`
				} `json:"context"`
			} `json:"decision"`
			Problem json.RawMessage `json:"problem"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(file, &cases); err != nil {
		t.Fatal(err)
	}
	written := map[entitlement.Reason]int{}
	for _, c := range cases.Cases {
		facts := c.Decision.Context
		var refusal error
		switch facts.Reason {
		case entitlement.ReasonStanding:
			refusal = entitlement.Standing{Stage: facts.Standing.Stage, Block: entitlement.BlockWrites}.Check(entitlement.Write)
		case entitlement.ReasonEntitlement:
			refusal = entitlement.Feature(facts.Entitlement.Feature)
		case entitlement.ReasonQuota:
			refusal = entitlement.Limit(facts.Quota.Name, facts.Quota.HardLimit, facts.Quota.Used)
		default:
			continue
		}
		// Compacted, not decoded: the members stay in the order mayi wrote them.
		var want bytes.Buffer
		if err := json.Compact(&want, c.Problem); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		denial, ok := errors.AsType[*entitlement.Denial](refusal)
		if !ok {
			t.Fatalf("%s: %v is not a denial", c.Name, refusal)
		}
		got, err := json.Marshal(problem.Problem{Denial: denial})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if !bytes.Equal(got, want.Bytes()) {
			t.Errorf("%s:\n got %s\nwant %s", c.Name, got, want.Bytes())
		}
		written[facts.Reason]++
	}
	for _, reason := range []entitlement.Reason{entitlement.ReasonStanding, entitlement.ReasonEntitlement, entitlement.ReasonQuota} {
		if written[reason] == 0 {
			t.Errorf("mayi's cases refuse nothing for %s", reason)
		}
	}
}

func TestADenialIsAProblemWithTheProductsDetail(t *testing.T) {
	d := entitlement.Limit("members", 5, 5)
	d.Detail = "Ask an owner to add seats."
	const want = `{"type":"https://shutthegoatup.com/mayi/problems/quota","title":"Limit reached","status":403,` +
		`"detail":"Ask an owner to add seats.","quota":{"name":"members","used":5,"hardLimit":5}}`
	if got, err := json.Marshal(problem.Problem{Denial: d}); err != nil || string(got) != want {
		t.Errorf("got %s, %v\nwant %s", got, err, want)
	}
}

func TestAProblemMarshalsTheSameHoweverItIsHeld(t *testing.T) {
	p := problem.Problem{Denial: entitlement.Limit("members", 5, 5)}
	byValue, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	inStruct, err := json.Marshal(struct{ Error problem.Problem }{p})
	if err != nil {
		t.Fatal(err)
	}
	byPointer, err := json.Marshal(&p)
	if err != nil {
		t.Fatal(err)
	}
	if string(byValue) != string(byPointer) || !strings.Contains(string(inStruct), string(byPointer)) {
		t.Errorf("by value %s, in a struct %s, by pointer %s", byValue, inStruct, byPointer)
	}
	if null, err := json.Marshal(problem.Problem{}); err != nil || string(null) != "null" {
		t.Errorf("a nil denial marshals as %s, %v", null, err)
	}
}

// read is what a client of mayi's makes of a problem.
type read struct {
	reason      entitlement.Reason
	detail      string
	name        string // the stage, the feature or the limit
	limit, used int64
}

// readProblem reads body as a client of mayi's would: a problem that is one of mayi's
// with exactly its facts, or a plain about:blank refusal, which has no reason. Any other
// body fails the test.
func readProblem(t *testing.T, body []byte) read {
	t.Helper()
	var p struct {
		Type     *string `json:"type"`
		Title    *string `json:"title"`
		Status   *int    `json:"status"`
		Detail   string  `json:"detail"`
		Standing *struct {
			Stage string `json:"stage"`
		} `json:"standing"`
		Entitlement *struct {
			Feature string `json:"feature"`
		} `json:"entitlement"`
		Quota *struct {
			Name      string `json:"name"`
			Used      *int64 `json:"used"`
			HardLimit *int64 `json:"hardLimit"`
		} `json:"quota"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	if p.Type == nil || p.Title == nil || p.Status == nil || *p.Status != http.StatusForbidden {
		t.Fatalf("%s: not a 403 problem with a type and a title", body)
	}
	exact := func(n *int64) bool { return n != nil && *n >= 0 && *n <= 1<<53-1 }
	facts := 0
	for _, present := range []bool{p.Standing != nil, p.Entitlement != nil, p.Quota != nil} {
		if present {
			facts++
		}
	}
	const types = "https://shutthegoatup.com/mayi/problems/"
	got := read{detail: p.Detail}
	switch {
	case *p.Type == "about:blank" && *p.Title == "Forbidden" && facts == 0:
	case *p.Type == types+"standing" && *p.Title == "Billing standing does not allow this" &&
		facts == 1 && p.Standing != nil && p.Standing.Stage != "":
		got.reason, got.name = entitlement.ReasonStanding, p.Standing.Stage
	case *p.Type == types+"entitlement" && *p.Title == "Not included in the plan" &&
		facts == 1 && p.Entitlement != nil && p.Entitlement.Feature != "":
		got.reason, got.name = entitlement.ReasonEntitlement, p.Entitlement.Feature
	case *p.Type == types+"quota" && *p.Title == "Limit reached" &&
		facts == 1 && p.Quota != nil && p.Quota.Name != "" && exact(p.Quota.Used) && exact(p.Quota.HardLimit):
		got.reason, got.name, got.limit, got.used = entitlement.ReasonQuota, p.Quota.Name, *p.Quota.HardLimit, *p.Quota.Used
	default:
		t.Fatalf("%s: neither one of mayi's problems with its facts nor a plain refusal", body)
	}
	return got
}

func TestEveryDenialIsAProblemAClientCanRead(t *testing.T) {
	const most = 1<<53 - 1
	cases := map[string]struct {
		denial error
		reason entitlement.Reason
	}{
		"a standing":                      {entitlement.Standing{Stage: "read_only", Block: entitlement.BlockWrites}.Check(entitlement.Write), entitlement.ReasonStanding},
		"a standing with no stage":        {entitlement.Standing{Block: entitlement.BlockWrites}.Check(entitlement.Write), ""},
		"a stage that is not UTF-8":       {entitlement.Standing{Stage: "read\xffonly", Block: entitlement.BlockWrites}.Check(entitlement.Write), ""},
		"a feature":                       {entitlement.Feature("exports"), entitlement.ReasonEntitlement},
		"a feature with no name":          {entitlement.Feature(""), ""},
		"a feature that is not UTF-8":     {entitlement.Feature("exp\xfforts"), ""},
		"a limit":                         {entitlement.Limit("seats", 5, 5), entitlement.ReasonQuota},
		"a limit of none":                 {entitlement.Limit("seats", 0, 0), entitlement.ReasonQuota},
		"a limit passed":                  {entitlement.Limit("seats", 5, 8), entitlement.ReasonQuota},
		"the largest counts":              {entitlement.Limit("seats", most, most), entitlement.ReasonQuota},
		"a limit with no name":            {entitlement.Limit("", 5, 5), ""},
		"a limit that is not UTF-8":       {entitlement.Limit("se\xffats", 5, 5), ""},
		"a negative limit":                {entitlement.Limit("seats", -1, 0), ""},
		"a negative use":                  {entitlement.Limit("seats", 5, -1), ""},
		"a limit too large to stay exact": {entitlement.Limit("seats", most+1, 0), ""},
		"a use too large to stay exact":   {entitlement.Limit("seats", 5, most+1), ""},
		"the zero denial":                 {&entitlement.Denial{}, ""},
	}
	for name, tc := range cases {
		for _, detail := range []string{"", "Ask an owner to add seats."} {
			t.Run(name+"/"+detail, func(t *testing.T) {
				made, ok := errors.AsType[*entitlement.Denial](tc.denial)
				if !ok {
					t.Fatalf("%v is not a denial", tc.denial)
				}
				d := *made
				d.Detail = detail
				rec := httptest.NewRecorder()
				problem.Problem{Denial: &d}.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/members", nil))
				if rec.Code != http.StatusForbidden || rec.Header().Get("Content-Type") != "application/problem+json" {
					t.Errorf("wrote %d %s", rec.Code, rec.Header().Get("Content-Type"))
				}
				// What the host reads back is what the client was sent.
				limit, most, taken := d.Limit()
				held := read{d.Reason(), detail, d.Stage() + d.Feature() + limit, most, taken}
				if got := readProblem(t, rec.Body.Bytes()); got != held || got.reason != tc.reason {
					t.Errorf("wrote %s: read as %+v, held as %+v, want reason %q", rec.Body, got, held, tc.reason)
				}
			})
		}
	}
}
