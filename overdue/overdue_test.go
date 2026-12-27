package overdue

import (
	"testing"
	"time"

	"github.com/shutthegoatup/billing/entitlement"
)

const day = 24 * time.Hour

var invoiced = Policy{
	{Name: "locked", After: 37 * day, Block: entitlement.BlockWrites | entitlement.BlockEntitlement},
	{Name: "grace", After: 0},
	{Name: "read_only", After: 7 * day, Block: entitlement.BlockWrites},
}

func TestPolicyAt(t *testing.T) {
	due := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		now        time.Time
		stage      string
		reads      bool
		writes     bool
		next       time.Time
		hasNoStage bool
	}{
		{now: due.Add(-time.Second), stage: "active", reads: true, writes: true, next: due},
		{now: due, stage: "grace", reads: true, writes: true, next: due.Add(7 * day)},
		{now: due.Add(7*day - time.Second), stage: "grace", reads: true, writes: true, next: due.Add(7 * day)},
		{now: due.Add(7 * day), stage: "read_only", reads: true, writes: false, next: due.Add(37 * day)},
		{now: due.Add(37 * day), stage: "locked", reads: false, writes: false, hasNoStage: true},
	}
	for _, tc := range cases {
		t.Run(tc.now.Sub(due).String(), func(t *testing.T) {
			st := invoiced.At(due, tc.now)
			if st.Stage != tc.stage || st.Allows(entitlement.Read) != tc.reads || st.Allows(entitlement.Write) != tc.writes {
				t.Errorf("At = %+v", st)
			}
			switch {
			case tc.hasNoStage && !st.Next.IsZero():
				t.Errorf("Next = %v after the last stage", st.Next)
			case !tc.hasNoStage && (st.Next.IsZero() || !st.Next.Equal(tc.next)):
				t.Errorf("Next = %v, want %v", st.Next, tc.next)
			}
		})
	}
}

func TestNothingOwedIsActive(t *testing.T) {
	if st := invoiced.At(time.Time{}, time.Now()); st.Stage != "active" || st.Block != 0 {
		t.Errorf("At = %+v", st)
	}
}

func TestOfStagesWithTheSameAfterTheLaterApplies(t *testing.T) {
	p := Policy{{Name: "grace", After: 0}, {Name: "read_only", After: 0, Block: entitlement.BlockWrites}}
	due := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if st := p.At(due, due); st.Stage != "read_only" {
		t.Errorf("At = %+v, want read_only", st)
	}
}

func TestAWaiverLiftsWhatItNamesUntilItEnds(t *testing.T) {
	due := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	until := due.Add(14 * day)
	keepWriting := Waiver{Lifts: entitlement.BlockWrites, Until: until}

	st := invoiced.At(due, due.Add(8*day)).Waive(due.Add(8*day), keepWriting)
	if st.Stage != "read_only" || !st.Allows(entitlement.Write) || st.Waived != entitlement.BlockWrites || st.Block != 0 || !st.Next.Equal(until) {
		t.Errorf("during the waiver: %+v", st)
	}
	if st := invoiced.At(due, until).Waive(until, keepWriting); st.Allows(entitlement.Write) || st.Waived != 0 {
		t.Errorf("as the waiver ends: %+v", st)
	}
	locked := invoiced.At(due, due.Add(40*day)).Waive(due.Add(40*day), Waiver{Lifts: entitlement.BlockWrites, Until: due.Add(60 * day)})
	if locked.Allows(entitlement.Read) || locked.Block != entitlement.BlockEntitlement || locked.Waived != entitlement.BlockWrites {
		t.Errorf("a waiver of changes lifted the plan block: %+v", locked)
	}
}

func TestAWaiverWithNoEndLiftsNothing(t *testing.T) {
	st := Standing{Standing: entitlement.Standing{Stage: "locked", Block: entitlement.BlockWrites | entitlement.BlockEntitlement}}
	if got := st.Waive(time.Now(), Waiver{Lifts: entitlement.BlockWrites | entitlement.BlockEntitlement}); got != st {
		t.Errorf("Waive = %+v", got)
	}
}

func TestAWaiverThatLiftsNothingLeavesNext(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	st := Standing{Standing: entitlement.Standing{Stage: "grace"}, Next: now.Add(7 * day)}
	if got := st.Waive(now, Waiver{Lifts: entitlement.BlockWrites, Until: now.Add(day)}); got != st {
		t.Errorf("Waive = %+v", got)
	}
}

func TestNextIsTheSoonerOfTheStageAndTheWaiver(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	st := Standing{Standing: entitlement.Standing{Stage: "read_only", Block: entitlement.BlockWrites}, Next: now.Add(30 * day)}
	if got := st.Waive(now, Waiver{Lifts: entitlement.BlockWrites, Until: now.Add(40 * day)}); !got.Next.Equal(now.Add(30 * day)) {
		t.Errorf("a later waiver moved Next: %+v", got)
	}
	if got := st.Waive(now, Waiver{Lifts: entitlement.BlockWrites, Until: now.Add(5 * day)}); !got.Next.Equal(now.Add(5 * day)) {
		t.Errorf("a sooner waiver did not move Next: %+v", got)
	}
}

func TestWaiversTogether(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	st := Standing{Standing: entitlement.Standing{Stage: "locked", Block: entitlement.BlockWrites | entitlement.BlockEntitlement}}
	got := st.Waive(now,
		Waiver{Lifts: entitlement.BlockWrites | entitlement.BlockEntitlement, Until: now.Add(-day)},
		Waiver{Lifts: entitlement.BlockEntitlement, Until: now.Add(10 * day)},
		Waiver{Lifts: entitlement.BlockWrites, Until: now.Add(3 * day)},
	)
	if got.Block != 0 || got.Waived != entitlement.BlockWrites|entitlement.BlockEntitlement || !got.Next.Equal(now.Add(3*day)) || got.Check(entitlement.Write) != nil {
		t.Errorf("Waive = %+v", got)
	}
}

func TestAWaiverLiftsTheNewBlocks(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	locked := Standing{Standing: entitlement.Standing{Stage: StageLocked, Block: entitlement.BlockWrites | entitlement.BlockChange | entitlement.BlockEntitlement | entitlement.BlockBilling}}

	renewing := locked.Waive(now, Waiver{Lifts: entitlement.BlockChange, Until: now.Add(day)})
	if !renewing.Allows(entitlement.Change) || renewing.Allows(entitlement.Read) || !renewing.Blocks(entitlement.BlockBilling) || renewing.Waived != entitlement.BlockChange {
		t.Errorf("a waiver of changes: %+v", renewing)
	}
	off := locked.Waive(now, Waiver{Lifts: ^entitlement.Block(0), Until: now.Add(day)})
	if off.Block != 0 || off.Waived != locked.Block || !off.Next.Equal(now.Add(day)) {
		t.Errorf("a waiver of everything: %+v", off)
	}
}
