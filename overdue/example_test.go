package overdue_test

import (
	"fmt"
	"time"

	"github.com/shutthegoatup/billing/entitlement"
	"github.com/shutthegoatup/billing/overdue"
)

func ExamplePolicy_At() {
	const day = 24 * time.Hour
	invoiced := overdue.Policy{
		{Name: overdue.StageGrace},
		{Name: overdue.StageReadOnly, After: 7 * day, Block: entitlement.BlockWrites | entitlement.BlockChange},
		{Name: overdue.StageLocked, After: 37 * day, Block: entitlement.BlockWrites | entitlement.BlockChange |
			entitlement.BlockEntitlement | entitlement.BlockBilling},
	}
	due := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, days := range []int{-1, 0, 7, 37} {
		st := invoiced.At(due, due.Add(time.Duration(days)*day))
		next := "-"
		if !st.Next.IsZero() {
			next = st.Next.Format(time.DateOnly)
		}
		fmt.Printf("day %3d: %-9s reads %-5v writes %-5v changes %-5v billing %-5v next %s\n", days, st.Stage,
			st.Allows(entitlement.Read), st.Allows(entitlement.Write), st.Allows(entitlement.Change), !st.Blocks(entitlement.BlockBilling), next)
	}
	// Output:
	// day  -1: active    reads true  writes true  changes true  billing true  next 2026-03-01
	// day   0: grace     reads true  writes true  changes true  billing true  next 2026-03-08
	// day   7: read_only reads true  writes false changes false billing true  next 2026-04-07
	// day  37: locked    reads false writes false changes false billing false next -
}

func ExampleStanding_Waive() {
	const day = 24 * time.Hour
	now := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	readOnly := overdue.Standing{Standing: entitlement.Standing{Stage: overdue.StageReadOnly, Block: entitlement.BlockWrites}}

	// Granted from the CRM while the renewal is agreed, and stored by the host with who
	// granted it and why.
	agreed := overdue.Waiver{Lifts: entitlement.BlockWrites, Until: now.Add(14 * day)}

	st := readOnly.Waive(now, agreed)
	fmt.Println(st.Stage, st.Allows(entitlement.Write), st.Next.Format(time.DateOnly))
	// Output: read_only true 2026-03-24
}
