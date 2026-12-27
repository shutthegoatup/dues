package entitlement

// Block is what billing stops a tenant doing. The bits follow Kill Bill's blocking states
// (blockEntitlement, blockChange, blockBilling), plus BlockWrites, which Kill Bill has no
// equivalent of. Their values are stable, so a host may store them, such as in a waiver.
//
// None of them does anything by itself. [Standing.Allows] answers for the bits about
// access; BlockBilling refuses no request and is the host's to act on, such as with
// [github.com/shutthegoatup/billing/stripe.Client.SetCollectionPaused].
type Block uint8

const (
	// BlockWrites makes the tenant read-only: it may read what it has, and change nothing.
	BlockWrites Block = 1 << iota
	// BlockEntitlement stops the paid plan granting anything (Kill Bill's
	// blockEntitlement), so even reads are refused.
	BlockEntitlement
	// BlockChange refuses a billing change (Kill Bill's blockChange): no new subscription
	// or add-on, and no change of plan or quantity. Not to be confused with the deprecated
	// BlockChanges, which is BlockWrites.
	BlockChange
	// BlockBilling stops charges accruing for the blocked period (Kill Bill's
	// blockBilling). It refuses no request: the host stops collection while it is set.
	BlockBilling
)

const (
	// BlockChanges is BlockWrites.
	//
	// Deprecated: use [BlockWrites]. Its name read as "billing changes", which is now
	// [BlockChange].
	BlockChanges = BlockWrites
	// BlockPlan is BlockEntitlement.
	//
	// Deprecated: use [BlockEntitlement], Kill Bill's name for it.
	BlockPlan = BlockEntitlement
)

// Access is what a request does. Paying, a link to pay or to update a card, and cancelling
// are never an Access: no standing refuses them, since they are how a tenant gets out of
// one.
type Access uint8

// Write is the zero Access, so an Access left unset is checked as strictly as it can be.
const (
	// Write changes the tenant's data.
	Write Access = iota
	// Read leaves everything as it was.
	Read
	// Change takes out or changes a plan, subscription or add-on, such as an upgrade or
	// more seats. A request that also writes data checks Write as well.
	Change
)

// Standing is where a tenant's billing stands at a moment. Its zero value blocks nothing.
type Standing struct {
	// Stage names it, such as "read_only". A client may show it, and a refusal carries it,
	// so a standing that blocks needs one.
	Stage string
	Block Block
}

// Blocks reports whether any of b is blocked.
func (s Standing) Blocks(b Block) bool { return s.Block&b != 0 }

// Allows reports whether a request is allowed. BlockEntitlement refuses a Read and a
// Write, BlockWrites a Write, and BlockChange a Change. The bits are orthogonal, as Kill
// Bill's are: BlockEntitlement alone leaves a Change allowed, so that a tenant whose
// subscription has ended can take out another, and a locked stage that should refuse one
// sets BlockChange too. An Access this package does not define is refused by any of them.
func (s Standing) Allows(a Access) bool {
	switch a {
	case Read:
		return !s.Blocks(BlockEntitlement)
	case Write:
		return !s.Blocks(BlockEntitlement | BlockWrites)
	case Change:
		return !s.Blocks(BlockChange)
	default:
		return !s.Blocks(BlockEntitlement | BlockWrites | BlockChange)
	}
}

// Check is [Standing.Allows] as an error: nil, or a [Denial] for the stage. A standing
// whose Stage is empty or not UTF-8 has no name to give a client, so its refusal is a
// plain one.
func (s Standing) Check(a Access) error {
	if s.Allows(a) {
		return nil
	}
	if !named(s.Stage) {
		return &Denial{}
	}
	return &Denial{reason: ReasonStanding, name: s.Stage}
}
