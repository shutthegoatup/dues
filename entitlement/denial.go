package entitlement

import (
	"fmt"
	"unicode/utf8"
)

// Reason is why a request was refused, as [mayi] names it.
//
// [mayi]: https://github.com/shutthegoatup/mayi
type Reason string

const (
	// ReasonStanding is a request the tenant's billing standing blocks.
	ReasonStanding Reason = "standing"
	// ReasonEntitlement is a feature the tenant's plan does not include.
	ReasonEntitlement Reason = "entitlement"
	// ReasonQuota is a limit of the tenant's plan that is used up.
	ReasonQuota Reason = "quota"
)

// Denial is a request refused because of what the tenant pays for, not who is asking. It
// is used as a *Denial, which is the error; find one in a chain with errors.AsType.
//
// [Standing.Check], [Feature] and [Limit] make one. It carries its reason and the facts
// of that reason, and never a plan to move to, a price or a link: those are the product's
// to put on its own page.
//
// A Denial with no reason is a plain refusal, which tells a client only that the answer is
// no. The zero Denial is one, and so is one made without a fact its reason needs.
//
// Package problem writes one for a client. encoding/json does not: it sees only Detail.
type Denial struct {
	// Detail is a sentence for a person, in the product's own words and language, or empty.
	Detail string

	reason      Reason
	name        string // the stage, the feature or the limit
	limit, used int64
}

// named reports whether name can be a fact. JSON cannot carry one that is not UTF-8, so
// a client would be sent a different name from the one the host reads back.
func named(name string) bool { return name != "" && utf8.ValidString(name) }

// Feature refuses a feature the tenant's plan does not include. A name that is empty or
// not UTF-8 gives a plain refusal.
func Feature(feature string) *Denial {
	if !named(feature) {
		return &Denial{}
	}
	return &Denial{reason: ReasonEntitlement, name: feature}
}

// maxCount is the largest integer every JSON reader keeps exact (RFC 7493).
const maxCount = 1<<53 - 1

// Limit refuses a request that would take used past limit. A name that is empty or not
// UTF-8, or a count that is negative or over 2^53-1, gives a plain refusal.
func Limit(name string, limit, used int64) *Denial {
	if !named(name) || limit < 0 || limit > maxCount || used < 0 || used > maxCount {
		return &Denial{}
	}
	return &Denial{reason: ReasonQuota, name: name, limit: limit, used: used}
}

// Reason is why the request was refused, and empty for a plain refusal.
func (d *Denial) Reason() Reason { return d.reason }

// Stage is the standing's stage, for ReasonStanding.
func (d *Denial) Stage() string {
	if d.reason != ReasonStanding {
		return ""
	}
	return d.name
}

// Feature is the feature the plan does not include, for ReasonEntitlement.
func (d *Denial) Feature() string {
	if d.reason != ReasonEntitlement {
		return ""
	}
	return d.name
}

// Limit is the limit that is used up and what is used of it, for ReasonQuota.
func (d *Denial) Limit() (name string, limit, used int64) {
	if d.reason != ReasonQuota {
		return "", 0, 0
	}
	return d.name, d.limit, d.used
}

// Error is the denial's Detail, or a sentence made from its facts.
func (d *Denial) Error() string {
	if d.Detail != "" {
		return d.Detail
	}
	switch d.reason {
	case ReasonStanding:
		return fmt.Sprintf("your account is %s until it is paid", d.name)
	case ReasonEntitlement:
		return d.name + " is not included in your plan"
	case ReasonQuota:
		return fmt.Sprintf("your plan's %s limit of %d is reached", d.name, d.limit)
	}
	return "not allowed"
}
