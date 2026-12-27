package entitlement_test

import (
	"errors"
	"fmt"

	"github.com/shutthegoatup/billing/entitlement"
)

func ExampleStanding_Check() {
	readOnly := entitlement.Standing{Stage: "read_only", Block: entitlement.BlockWrites}
	fmt.Println(readOnly.Check(entitlement.Read))

	err := readOnly.Check(entitlement.Write)
	d, ok := errors.AsType[*entitlement.Denial](err)
	fmt.Println(ok, d.Reason(), err)
	// Output:
	// <nil>
	// true standing your account is read_only until it is paid
}
