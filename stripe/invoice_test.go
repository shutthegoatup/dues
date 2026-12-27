package stripe

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// invoicesByStatus answers GET /v1/invoices with the pages given for each status, a page
// per starting_after, and records every query asked.
func invoicesByStatus(t *testing.T, pages map[string][]string) (*Client, *[]url.Values) {
	t.Helper()
	var asked []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = append(asked, q)
		status := pages[q.Get("status")]
		page := 0
		if after := q.Get("starting_after"); after != "" {
			page, _ = strconv.Atoi(strings.TrimPrefix(after, q.Get("status")+"_"))
		}
		if page >= len(status) {
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		more := page+1 < len(status)
		fmt.Fprintf(w, `{"has_more":%v,"data":[%s]}`, more, status[page])
	}))
	t.Cleanup(srv.Close)
	return &Client{APIKey: "sk_test", BaseURL: srv.URL}, &asked
}

func TestUnpaidSinceIsWhenTheOldestInvoiceOwedWasDue(t *testing.T) {
	c, asked := invoicesByStatus(t, map[string][]string{
		"open": {
			`{"id":"open_1","status":"open","status_transitions":{"finalized_at":1767225600}}`,
			`{"id":"open_2","status":"open","due_date":1764547200,"status_transitions":{"finalized_at":1761955200}}`,
		},
	})
	since, err := c.UnpaidSince(t.Context(), "cus_1")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Unix(1764547200, 0); !since.Equal(want) {
		t.Errorf("UnpaidSince = %v, want %v: an invoice's due date, on a later page, not its finalising", since, want)
	}
	for _, q := range *asked {
		if q.Get("customer") != "cus_1" || q.Get("limit") != "100" || q.Get("status") != "open" {
			t.Errorf("asked %v", q)
		}
	}
	if len(*asked) != 2 {
		t.Errorf("asked %d pages, want both pages of open invoices", len(*asked))
	}
}

// Marking an invoice uncollectible is how a host forgives it, as Kill Bill's write-off.
func TestAnUncollectibleInvoiceIsNotOwed(t *testing.T) {
	c, asked := invoicesByStatus(t, map[string][]string{
		"open":          {`{"id":"open_1","status":"open","status_transitions":{"finalized_at":1769904000}}`},
		"uncollectible": {`{"id":"uncollectible_1","status":"uncollectible","status_transitions":{"finalized_at":1700000000}}`},
	})
	if since, err := c.UnpaidSince(t.Context(), "cus_1"); err != nil || !since.Equal(time.Unix(1769904000, 0)) {
		t.Errorf("UnpaidSince = %v, %v: an older written-off invoice still counted", since, err)
	}
	for _, q := range *asked {
		if q.Get("status") == "uncollectible" {
			t.Errorf("asked for uncollectible invoices: %v", q)
		}
	}
}

func TestACustomerOwingNothingIsUnpaidSinceNever(t *testing.T) {
	c, _ := invoicesByStatus(t, map[string][]string{})
	if since, err := c.UnpaidSince(t.Context(), "cus_1"); err != nil || !since.IsZero() {
		t.Errorf("UnpaidSince = %v, %v, want zero", since, err)
	}
}

func TestUnpaidSinceNeedsACustomerAndReturnsStripesRefusal(t *testing.T) {
	if _, err := refusingServer(t).UnpaidSince(t.Context(), ""); err == nil {
		t.Error("UnpaidSince with no customer succeeded")
	}
	c, _ := stripeServer(t, http.StatusUnauthorized, `{"error":{"type":"invalid_request_error","message":"Invalid API Key"}}`)
	if since, err := c.UnpaidSince(t.Context(), "cus_1"); err == nil || !since.IsZero() {
		t.Errorf("UnpaidSince = %v, %v: a failed read is not owing nothing", since, err)
	}
}

func TestMarkPaidOutOfBand(t *testing.T) {
	c, got := stripeServer(t, http.StatusOK, `{"id":"in_1","status":"paid","total":2500,"currency":"gbp"}`)
	inv, err := c.MarkPaidOutOfBand(t.Context(), PaidOutOfBandParams{InvoiceID: "in/1", IdempotencyKey: "cash:7"})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.rawPath != "/v1/invoices/in%2F1/pay" || got.form.Get("paid_out_of_band") != "true" {
		t.Errorf("sent %s %s %v", got.method, got.rawPath, got.form)
	}
	if got.header.Get("Idempotency-Key") != "cash:7" {
		t.Errorf("Idempotency-Key %q", got.header.Get("Idempotency-Key"))
	}
	if inv.Status != InvoicePaid || inv.Currency != "GBP" {
		t.Errorf("returned %+v", inv)
	}
	if _, err := refusingServer(t).MarkPaidOutOfBand(t.Context(), PaidOutOfBandParams{}); err == nil {
		t.Error("MarkPaidOutOfBand with no invoice succeeded")
	}
}

func TestMarkPaidOutOfBandReturnsStripesRefusal(t *testing.T) {
	c, _ := stripeServer(t, http.StatusBadRequest, `{"error":{"type":"invalid_request_error","code":"invoice_already_paid","message":"Invoice is already paid"}}`)
	_, err := c.MarkPaidOutOfBand(t.Context(), PaidOutOfBandParams{InvoiceID: "in_1", IdempotencyKey: "cash:7"})
	if e, ok := errors.AsType[*Error](err); !ok || e.Code != "invoice_already_paid" {
		t.Errorf("MarkPaidOutOfBand = %v, want Stripe's refusal", err)
	}
}
