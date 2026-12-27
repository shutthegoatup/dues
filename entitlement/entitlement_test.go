package entitlement

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCheckNamesTheStage(t *testing.T) {
	st := Standing{Stage: "read_only", Block: BlockWrites}
	if err := st.Check(Read); err != nil {
		t.Errorf("a read was refused: %v", err)
	}
	d, ok := errors.AsType[*Denial](fmt.Errorf("creating a workspace: %w", st.Check(Write)))
	if !ok || d.Reason() != ReasonStanding || d.Stage() != "read_only" {
		t.Errorf("denial %+v", d)
	}
}

func TestADenialIsAProblemWithTheProductsDetail(t *testing.T) {
	d := Limit("members", 5, 5)
	d.Detail = "Ask an owner to add seats."
	const want = `{"type":"https://shutthegoatup.com/mayi/problems/quota","title":"Limit reached","status":403,` +
		`"detail":"Ask an owner to add seats.","quota":{"name":"members","used":5,"hardLimit":5}}`
	if got, err := json.Marshal(d); err != nil || string(got) != want {
		t.Errorf("got %s, %v\nwant %s", got, err, want)
	}
}

func TestErrorIsTheDetailOrASentenceFromTheFacts(t *testing.T) {
	cases := map[string]error{
		"exports is not included in your plan":    Feature("exports"),
		"your plan's seats limit of 5 is reached": Limit("seats", 5, 5),
		"your account is locked until it is paid": Standing{Stage: "locked", Block: BlockEntitlement}.Check(Read),
		"a sentence of the host's own":            &Denial{Detail: "a sentence of the host's own"},
		"not allowed":                             &Denial{},
	}
	for want, err := range cases {
		t.Run(want, func(t *testing.T) {
			if got := err.Error(); got != want {
				t.Errorf("Error = %q, want %q", got, want)
			}
		})
	}
}

func TestADenialMarshalsAsAProblemHoweverItIsHeld(t *testing.T) {
	d := Limit("members", 5, 5)
	byValue, err := json.Marshal(*d)
	if err != nil {
		t.Fatal(err)
	}
	inStruct, err := json.Marshal(struct{ Error Denial }{*d})
	if err != nil {
		t.Fatal(err)
	}
	byPointer, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(byValue) != string(byPointer) || !strings.Contains(string(inStruct), string(byPointer)) {
		t.Errorf("by value %s, in a struct %s, by pointer %s", byValue, inStruct, byPointer)
	}
	if null, err := json.Marshal((*Denial)(nil)); err != nil || string(null) != "null" {
		t.Errorf("a nil denial marshals as %s, %v", null, err)
	}
}

func TestAnUnsetAccessIsAWrite(t *testing.T) {
	var unset Access
	if (Standing{Block: BlockWrites}).Allows(unset) {
		t.Error("a read-only standing allows an Access left unset")
	}
}

func TestAllows(t *testing.T) {
	const other Access = 200
	refused := map[Block][]Access{
		0:                         {},
		BlockWrites:               {Write, other},
		BlockEntitlement:          {Read, Write, other},
		BlockChange:               {Change, other},
		BlockBilling:              {},
		BlockWrites | BlockChange: {Write, Change, other},
		BlockWrites | BlockChange | BlockEntitlement | BlockBilling: {Read, Write, Change, other},
	}
	for b, want := range refused {
		for _, a := range []Access{Read, Write, Change, other} {
			st := Standing{Stage: "s", Block: b}
			if got := st.Allows(a); got == slices.Contains(want, a) {
				t.Errorf("Block %04b allows Access %d = %v", b, a, got)
			}
			if (st.Check(a) == nil) != st.Allows(a) {
				t.Errorf("Block %04b: Check(%d) disagrees with Allows", b, a)
			}
		}
	}
	// Every combination: each Access is refused by its own bits and by no other.
	refusedBy := map[Access]Block{
		Read: BlockEntitlement, Write: BlockEntitlement | BlockWrites, Change: BlockChange,
		other: BlockEntitlement | BlockWrites | BlockChange,
	}
	for b := range Block(16) {
		for a, by := range refusedBy {
			if got := (Standing{Block: b}).Allows(a); got != (b&by == 0) {
				t.Errorf("Block %04b allows Access %d = %v", b, a, got)
			}
		}
	}
}

func TestTheDeprecatedNamesKeepTheirValues(t *testing.T) {
	if BlockChanges != BlockWrites || BlockPlan != BlockEntitlement || BlockWrites != 1 || BlockEntitlement != 2 {
		t.Errorf("BlockChanges %d, BlockPlan %d, BlockWrites %d, BlockEntitlement %d", BlockChanges, BlockPlan, BlockWrites, BlockEntitlement)
	}
	if BlockChange != 4 || BlockBilling != 8 {
		t.Errorf("BlockChange %d, BlockBilling %d", BlockChange, BlockBilling)
	}
}
