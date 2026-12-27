package entitlement

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// mayiCases is testdata/mayi/decide.json: what mayi 0.1 says a producer decides. It is
// spec/cases/decide.json of github.com/shutthegoatup/mayi at commit ffb5850.
type mayiCases struct {
	Catalogue []struct {
		Name   string `json:"name"`
		Access string `json:"access"`
	} `json:"catalogue"`
	Cases []struct {
		Name  string `json:"name"`
		Asked struct {
			Action string `json:"action"`
		} `json:"asked"`
		Inputs struct {
			Permitted *bool `json:"permitted"`
			Standing  *struct {
				Stage  string   `json:"stage"`
				Blocks []string `json:"blocks"`
			} `json:"standing"`
		} `json:"inputs"`
		Decision struct {
			Context struct {
				Reason Reason          `json:"reason"`
				Error  json.RawMessage `json:"error"`
			} `json:"context"`
		} `json:"decision"`
	} `json:"cases"`
}

func loadMayiCases(t *testing.T) mayiCases {
	t.Helper()
	file, err := os.ReadFile("testdata/mayi/decide.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases mayiCases
	if err := json.Unmarshal(file, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestAStandingRefusesWhatMayiSaysItBlocks(t *testing.T) {
	blocks := map[string]Block{"writes": BlockWrites, "entitlement": BlockEntitlement, "change": BlockChange, "billing": BlockBilling}
	accesses := map[string]Access{"read": Read, "write": Write, "change": Change}
	cases := loadMayiCases(t)
	accessOf := map[string]string{}
	for _, action := range cases.Catalogue {
		accessOf[action.Name] = action.Access
	}

	type outcome struct {
		access  Access
		refused bool
	}
	seen := map[outcome]bool{}
	for _, c := range cases.Cases {
		access, checked := accesses[accessOf[c.Asked.Action]]
		in := c.Inputs
		// mayi asks about standing only for a person who is permitted, and never for an
		// exempt action, which is no Access here.
		if !checked || in.Permitted == nil || !*in.Permitted || in.Standing == nil {
			continue
		}
		st := Standing{Stage: in.Standing.Stage}
		for _, name := range in.Standing.Blocks {
			st.Block |= blocks[name]
		}
		refused := st.Check(access) != nil
		// mayi has no answer where only a block it does not know might refuse, and a
		// Standing cannot hold such a block. A block renamed there still fails below: its
		// cases expect a refusal that the blocks here no longer give.
		if !refused && c.Decision.Context.Error != nil {
			continue
		}
		if want := c.Decision.Context.Reason == ReasonStanding; refused != want {
			t.Errorf("%s: refused = %v, want %v", c.Name, refused, want)
		}
		seen[outcome{access, refused}] = true
	}
	for _, access := range []Access{Read, Write, Change} {
		if !seen[outcome{access, true}] || !seen[outcome{access, false}] {
			t.Errorf("mayi's cases do not both refuse and allow access %d", access)
		}
	}
}

func TestADenialGivesBackOnlyItsOwnFacts(t *testing.T) {
	standing, _ := errors.AsType[*Denial](Standing{Stage: "locked", Block: BlockEntitlement}.Check(Read))
	cases := map[string]struct {
		denial      *Denial
		stage       string
		feature     string
		limit       string
		most, taken int64
	}{
		"a standing": {denial: standing, stage: "locked"},
		"a feature":  {denial: Feature("exports"), feature: "exports"},
		"a limit":    {denial: Limit("seats", 5, 3), limit: "seats", most: 5, taken: 3},
		"plain":      {denial: Limit("", 5, 3)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			limit, most, taken := tc.denial.Limit()
			if tc.denial.Stage() != tc.stage || tc.denial.Feature() != tc.feature ||
				limit != tc.limit || most != tc.most || taken != tc.taken {
				t.Errorf("stage %q, feature %q, limit %q %d %d", tc.denial.Stage(), tc.denial.Feature(), limit, most, taken)
			}
		})
	}
}
