package stripe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// CustomerParams is what [Client.CreateCustomer] asks Stripe for.
type CustomerParams struct {
	Name     string
	Email    string
	Metadata map[string]string
	// IdempotencyKey should be the host's tenant id, so a retry within a day returns the
	// first attempt's answer, not a second customer. See [Client] for what it cannot do.
	IdempotencyKey string
}

// CreateCustomer creates a customer and returns its id.
func (c *Client) CreateCustomer(ctx context.Context, p CustomerParams) (string, error) {
	form := url.Values{"name": {p.Name}}
	if p.Email != "" {
		form.Set("email", p.Email)
	}
	if err := setMetadata(form, p.Metadata); err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, call{method: http.MethodPost, path: "/v1/customers", form: form, idempotencyKey: p.IdempotencyKey}, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Customer is a Stripe customer, as much of it as billing needs.
type Customer struct {
	ID    string
	Email string
	// DefaultPaymentMethod is what Stripe charges the customer's invoices to, such as the
	// card the portal's card flow takes. Empty when there is none.
	DefaultPaymentMethod string
	Deleted              bool
}

// HasPaymentMethod reports whether the customer's invoices have something to be charged to.
// It does not say a charge will succeed: a card can still decline, and the subscription's
// status then says so.
func (c Customer) HasPaymentMethod() bool { return !c.Deleted && c.DefaultPaymentMethod != "" }

// GetCustomer returns the customer as Stripe has it now. A customer deleted in Stripe is
// returned with Deleted set, not as an error.
func (c *Client) GetCustomer(ctx context.Context, id string) (Customer, error) {
	if id == "" {
		return Customer{}, errors.New("stripe: no customer id")
	}
	var out struct {
		ID              string `json:"id"`
		Email           string `json:"email"`
		Deleted         bool   `json:"deleted"`
		InvoiceSettings struct {
			DefaultPaymentMethod json.RawMessage `json:"default_payment_method"`
		} `json:"invoice_settings"`
		// A card attached through the older Sources API is charged when no default payment
		// method is set.
		DefaultSource json.RawMessage `json:"default_source"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/customers/" + url.PathEscape(id)}, &out); err != nil {
		return Customer{}, err
	}
	method := objectID(out.InvoiceSettings.DefaultPaymentMethod)
	if method == "" {
		method = objectID(out.DefaultSource)
	}
	return Customer{ID: out.ID, Email: out.Email, DefaultPaymentMethod: method, Deleted: out.Deleted}, nil
}

// PortalParams is the customer portal session [Client.CreatePortalSession] asks for.
type PortalParams struct {
	CustomerID string
	// ReturnURL is where the customer is sent back to.
	ReturnURL string
	// CardOnly limits the session to taking a new card, which later invoices are charged
	// to, and sends the customer back once it is taken.
	CardOnly bool
}

// CreatePortalSession starts a customer portal session and returns the URL to send the
// customer to.
func (c *Client) CreatePortalSession(ctx context.Context, p PortalParams) (sessionURL string, err error) {
	form := url.Values{"customer": {p.CustomerID}, "return_url": {p.ReturnURL}}
	if p.CardOnly {
		form.Set("flow_data[type]", "payment_method_update")
		form.Set("flow_data[after_completion][type]", "redirect")
		form.Set("flow_data[after_completion][redirect][return_url]", p.ReturnURL)
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, call{method: http.MethodPost, path: "/v1/billing_portal/sessions", form: form, sets: true}, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}
