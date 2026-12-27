package entitlement_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/shutthegoatup/billing/entitlement"
)

func ExampleDenial() {
	createWorkspace := func(workspaces, limit int64) error {
		if workspaces >= limit {
			return entitlement.Limit("workspaces", limit, workspaces)
		}
		return nil
	}

	err := fmt.Errorf("creating a workspace: %w", createWorkspace(3, 3))
	if d, ok := errors.AsType[*entitlement.Denial](err); ok {
		rec := httptest.NewRecorder()
		d.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/workspaces", nil))
		fmt.Println(rec.Code, rec.Header().Get("Content-Type"))
		fmt.Println(rec.Body.String())
	}
	// Output:
	// 403 application/problem+json
	// {"type":"https://shutthegoatup.com/mayi/problems/quota","title":"Limit reached","status":403,"quota":{"name":"workspaces","used":3,"hardLimit":3}}
}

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
