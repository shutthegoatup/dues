// Package overdue works out a tenant's billing standing from how long it has owed.
//
// A [Policy] is a host's terms: stages after an unpaid due date, each with what it blocks.
// The due date is one [github.com/shutthegoatup/billing/stripe.Client.UnpaidSince] reads,
// or the host's own record for a tenant invoiced by hand. The policy may differ from one
// tenant to the next, so a failed payment changes nothing by itself: only time past the
// due date does.
//
//	st := policy.At(due, now).Waive(now, waivers...)
//	if err := st.Check(entitlement.Write); err != nil {
//		return err // an *entitlement.Denial
//	}
//
// A [Waiver] lifts some of a stage's blocks until a time, such as a grant from the CRM that
// keeps a tenant out of a lock while its renewal is agreed. One that lifts every block is
// Kill Bill's OVERDUE_ENFORCEMENT_OFF, except that it ends.
//
// What the blocks mean, and what they refuse, is package entitlement's, as Kill Bill's
// overdue module sets the blocking states its entitlement module defines.
package overdue

import (
	"cmp"
	"slices"
	"time"

	"github.com/shutthegoatup/billing/entitlement"
)

// The canonical names of a standing's stages. [StageActive] is the stage before a
// [Policy]'s first; the others are names for a policy's stages that every product shares,
// so a client can tell them apart without knowing the product.
const (
	// StageActive blocks nothing because nothing is owed.
	StageActive = "active"
	// StageGrace is owing, with nothing blocked yet.
	StageGrace = "grace"
	// StageReadOnly is usually [entitlement.BlockWrites] | [entitlement.BlockChange].
	StageReadOnly = "read_only"
	// StageLocked is usually every block.
	StageLocked = "locked"
)

// Stage is one step of a [Policy]: from After past the due date, its blocks apply.
type Stage struct {
	Name  string
	After time.Duration
	Block entitlement.Block
}

// Policy is what happens to a tenant that has not paid by its due date, one stage after
// another. Before the first stage the tenant's stage is [StageActive]. Of two stages with
// the same After, the later in the policy applies.
//
//	overdue.Policy{
//		{Name: overdue.StageGrace},
//		{Name: overdue.StageReadOnly, After: 7 * day, Block: entitlement.BlockWrites | entitlement.BlockChange},
//		{Name: overdue.StageLocked, After: 37 * day, Block: entitlement.BlockWrites | entitlement.BlockChange |
//			entitlement.BlockEntitlement | entitlement.BlockBilling},
//	}
type Policy []Stage

// At returns the standing, at now, of a tenant whose payment fell due at due. A zero due
// means nothing is owed.
func (p Policy) At(due, now time.Time) Standing {
	st := Standing{Standing: entitlement.Standing{Stage: StageActive}}
	if due.IsZero() {
		return st
	}
	for _, stage := range p.ordered() {
		start := due.Add(stage.After)
		if now.Before(start) {
			st.Next = start
			return st
		}
		st = Standing{Standing: entitlement.Standing{Stage: stage.Name, Block: stage.Block}}
	}
	return st
}

func (p Policy) ordered() Policy {
	return slices.SortedStableFunc(slices.Values(p), func(a, b Stage) int { return cmp.Compare(a.After, b.After) })
}

// Standing is a tenant's standing at a moment, and when to work it out again.
type Standing struct {
	entitlement.Standing
	// Next is when the next stage starts, if one is due without anything being paid, and
	// zero otherwise. It is when to schedule what should happen as that stage begins.
	Next time.Time
	// Waived is what a [Waiver] lifted: blocks the stage has that do not apply now.
	Waived entitlement.Block
}

// Waiver lifts some of a standing's blocks until a time, such as keeping a tenant out of a
// lock while its renewal is agreed. It always ends, since one that did not would be
// access given away and forgotten: a waiver with a zero Until lifts nothing. The host
// stores who granted it and why. One that lifts every block is Kill Bill's
// OVERDUE_ENFORCEMENT_OFF, except that it ends.
type Waiver struct {
	Lifts entitlement.Block
	Until time.Time
}

// Waive returns s with what the waivers lift, of those not ended at now, removed from its
// blocks and recorded in Waived. Next is no later than the end of a waiver that lifted
// something, so the standing is worked out again by the time a block returns.
func (s Standing) Waive(now time.Time, waivers ...Waiver) Standing {
	for _, w := range waivers {
		lifted := s.Block & w.Lifts
		if lifted == 0 || !now.Before(w.Until) {
			continue
		}
		s.Block &^= lifted
		s.Waived |= lifted
		if s.Next.IsZero() || w.Until.Before(s.Next) {
			s.Next = w.Until
		}
	}
	return s
}
