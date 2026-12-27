// Package entitlement is what a tenant's billing lets it do now, and the refusal of what it
// does not.
//
// A [Standing] is what billing blocks, as bits that follow Kill Bill's blocking states:
//
//	Block             Kill Bill         Meaning
//	BlockWrites       (none)            read-only: reads allowed, writes refused
//	BlockEntitlement  blockEntitlement  the paid plan grants nothing: reads and writes refused
//	BlockChange       blockChange       no new plan, subscription or add-on, and no change to one
//	BlockBilling      blockBilling      nothing accrues for the period: the host pauses collection
//
// None of them acts by itself. [Standing.Allows] refuses the [Access] each covers, and
// BlockBilling refuses nothing: the host reconciles its provider with it, such as with
// [github.com/shutthegoatup/billing/stripe.Client.SetCollectionPaused]. Paying, a link to
// pay or update a card, and cancelling are never refused.
//
// A standing usually comes from how long the tenant has owed, which package overdue works
// out. A host may also make one itself, such as for a subscription that has ended.
//
// [Standing.Check] treats a blocked entitlement as a locked account and refuses even reads.
// A product with a free plan to fall back to asks [Standing.Blocks] for [BlockEntitlement]
// first, and checks what the free plan allows instead.
//
// What each plan includes stays in the product. When the product refuses a request because
// of the plan, its standing or a limit, it returns a [Denial], which package problem writes
// as an HTTP response:
//
//	if err := standing.Check(entitlement.Write); err != nil {
//		return err
//	}
//	...
//	if d, ok := errors.AsType[*entitlement.Denial](err); ok {
//		problem.Problem{Denial: d}.ServeHTTP(w, r)
//	}
package entitlement
