package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Domain registration (/v1/registrar/...). Domains are paid by card only:
// an order is created, then checked out with a saved card. Prices are
// decimal strings in USD.

// Registrar ErrorInfo reasons the provider reacts to.
const (
	// ReasonRequiresPortalVerification: the card needs 3-D Secure and the
	// caller cannot run it; metadata "portal_url" is where a person finishes.
	ReasonRequiresPortalVerification = "REQUIRES_PORTAL_VERIFICATION"
	// ReasonReauthRequired: the action needs a step-up token, which only a
	// signed-in person can get.
	ReasonReauthRequired = "REAUTH_REQUIRED"
	// ReasonTermsNotAccepted: accept_terms_version is not the current version
	// (metadata "terms_version").
	ReasonTermsNotAccepted = "TERMS_NOT_ACCEPTED"
	// ReasonAutoRenewAlreadyCharged: this term's renewal is paid already.
	ReasonAutoRenewAlreadyCharged = "AUTO_RENEW_ALREADY_CHARGED"
)

// Reason returns the reason of the error's first google.rpc.ErrorInfo detail, or "".
func (e *Error) Reason() string {
	if d := e.info(); d != nil {
		return d.Reason
	}
	return ""
}

// Metadata returns a metadata value of the error's first ErrorInfo detail, or "".
func (e *Error) Metadata(key string) string {
	if d := e.info(); d != nil {
		return d.Metadata[key]
	}
	return ""
}

func (e *Error) info() *ErrorDetail {
	for i := range e.Details {
		if strings.HasSuffix(e.Details[i].Type, "google.rpc.ErrorInfo") && e.Details[i].Reason != "" {
			return &e.Details[i]
		}
	}
	return nil
}

// ErrorReason returns the ErrorInfo reason of an API error, or "".
func ErrorReason(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason()
	}
	return ""
}

// ErrorMetadata returns an ErrorInfo metadata value of an API error, or "".
func ErrorMetadata(err error, key string) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Metadata(key)
	}
	return ""
}

// --- Types ---

// DomainSearchResult is one availability row.
type DomainSearchResult struct {
	Name           string `json:"name"`
	TLD            string `json:"tld"`
	Availability   string `json:"availability"`
	Reason         string `json:"reason"`
	Currency       string `json:"currency"`
	FirstYearPrice string `json:"firstYearPrice"`
	RenewalPrice   string `json:"renewalPrice"`
	TransferPrice  string `json:"transferPrice"`
	PrivacyPrice   string `json:"privacyPrice"`
	PrivacyAllowed bool   `json:"privacyAllowed"`
	DNSSECAllowed  bool   `json:"dnssecAllowed"`
	IsPromotion    bool   `json:"isPromotion"`
	MinYears       int32  `json:"minYears"`
	MaxYears       int32  `json:"maxYears"`
	OwnedByCaller  bool   `json:"ownedByCaller"`
}

// TLDPrice is one row of the public price list.
type TLDPrice struct {
	TLD               string `json:"tld"`
	Currency          string `json:"currency"`
	RegisterPrice     string `json:"registerPrice"`
	RenewPrice        string `json:"renewPrice"`
	TransferPrice     string `json:"transferPrice"`
	RestorePrice      string `json:"restorePrice"`
	PrivacyPrice      string `json:"privacyPrice"`
	IsPromotion       bool   `json:"isPromotion"`
	Featured          bool   `json:"featured"`
	MinYears          int32  `json:"minYears"`
	MaxYears          int32  `json:"maxYears"`
	PrivacyAllowed    bool   `json:"privacyAllowed"`
	DNSSECAllowed     bool   `json:"dnssecAllowed"`
	TransferSupported bool   `json:"transferSupported"`
	Eligibility       string `json:"eligibility"`
	Category          string `json:"category"`
}

// DomainOrderItemInput is one item of a new order.
type DomainOrderItemInput struct {
	Kind         string   `json:"kind"`
	DomainName   string   `json:"domainName"`
	Years        int32    `json:"years,omitempty"`
	WhoisPrivacy *bool    `json:"whoisPrivacy,omitempty"`
	AutoRenew    *bool    `json:"autoRenew,omitempty"`
	ContactID    string   `json:"contactId,omitempty"`
	NsMode       string   `json:"nsMode,omitempty"`
	Nameservers  []string `json:"nameservers,omitempty"`
	DNSSEC       *bool    `json:"dnssec,omitempty"`
}

// CreateDomainOrderInput creates an order (quote).
type CreateDomainOrderInput struct {
	Items          []DomainOrderItemInput `json:"items"`
	IdempotencyKey string                 `json:"idempotencyKey"`
	ContactID      string                 `json:"contactId,omitempty"`
}

// DomainOrderItem is one line of an order.
type DomainOrderItem struct {
	ID                 string `json:"id"`
	Kind               string `json:"kind"`
	DomainName         string `json:"domainName"`
	Years              int32  `json:"years"`
	Availability       string `json:"availability"`
	UnavailableReason  string `json:"unavailableReason"`
	State              string `json:"state"`
	FailureCode        string `json:"failureCode"`
	FailureMessage     string `json:"failureMessage"`
	RegisteredDomainID string `json:"registeredDomainId"`
}

// DomainOrder is a domain order.
type DomainOrder struct {
	ID             string            `json:"id"`
	State          string            `json:"state"`
	Currency       string            `json:"currency"`
	Total          string            `json:"total"`
	Items          []DomainOrderItem `json:"items"`
	FailureCode    string            `json:"failureCode"`
	FailureMessage string            `json:"failureMessage"`
	TermsVersion   string            `json:"termsVersion"`
}

// Final reports whether the order is completed, partially completed, failed,
// canceled or expired.
func (o *DomainOrder) Final() bool {
	switch o.State {
	case "DOMAIN_ORDER_STATE_COMPLETED", "DOMAIN_ORDER_STATE_PARTIALLY_COMPLETED", "DOMAIN_ORDER_STATE_FAILED",
		"DOMAIN_ORDER_STATE_CANCELED", "DOMAIN_ORDER_STATE_EXPIRED":
		return true
	}
	return false
}

// CheckoutDomainOrderInput pays an order with a card.
type CheckoutDomainOrderInput struct {
	PaymentMethodID    string `json:"paymentMethodId"`
	IdempotencyKey     string `json:"idempotencyKey"`
	AcceptTermsVersion string `json:"acceptTermsVersion"`
	MitConsent         bool   `json:"mitConsent"`
}

// CheckoutDomainOrderResult is the checkout response.
type CheckoutDomainOrderResult struct {
	State          string       `json:"state"`
	Order          *DomainOrder `json:"order"`
	RequiresAction bool         `json:"requiresAction"`
}

// DomainDNSSEC is a registered domain's DNSSEC state.
type DomainDNSSEC struct {
	Mode   string `json:"mode"`
	Status string `json:"status"`
}

// RegisteredDomain is a domain the organization holds.
type RegisteredDomain struct {
	ID                     string        `json:"id"`
	Name                   string        `json:"name"`
	TLD                    string        `json:"tld"`
	State                  string        `json:"state"`
	Holds                  []string      `json:"holds"`
	RegistrarName          string        `json:"registrarName"`
	RegisteredAt           *time.Time    `json:"registeredAt,omitempty"`
	ExpiresAt              *time.Time    `json:"expiresAt,omitempty"`
	RenewBy                *time.Time    `json:"renewBy,omitempty"`
	AutoRenew              bool          `json:"autoRenew"`
	RenewalPaymentMethodID string        `json:"renewalPaymentMethodId"`
	TransferLock           bool          `json:"transferLock"`
	WhoisPrivacy           bool          `json:"whoisPrivacy"`
	NsMode                 string        `json:"nsMode"`
	Nameservers            []string      `json:"nameservers"`
	DNSZoneID              string        `json:"dnsZoneId"`
	DNSSEC                 *DomainDNSSEC `json:"dnssec,omitempty"`
	RegistrantContactID    string        `json:"registrantContactId"`
	RegistrantDisplayName  string        `json:"registrantDisplayName"`
	OperationPending       bool          `json:"operationPending"`
}

// DomainContactInput holds a contact's writable fields.
type DomainContactInput struct {
	Kind           string          `json:"kind,omitempty"`
	Label          string          `json:"label,omitempty"`
	FirstName      string          `json:"firstName"`
	LastName       string          `json:"lastName"`
	Organization   string          `json:"organization,omitempty"`
	Email          string          `json:"email"`
	Phone          string          `json:"phone"`
	PhoneExt       string          `json:"phoneExt,omitempty"`
	Fax            string          `json:"fax,omitempty"`
	Street         string          `json:"street"`
	Street2        string          `json:"street2,omitempty"`
	City           string          `json:"city"`
	State          string          `json:"state,omitempty"`
	PostalCode     string          `json:"postalCode,omitempty"`
	Country        string          `json:"country"`
	VATID          string          `json:"vatId,omitempty"`
	ExtensionData  json.RawMessage `json:"extensionData,omitempty"`
	IsDefault      bool            `json:"isDefault"`
	ConsentPublish bool            `json:"consentPublish"`
}

// DomainContact is a registrant/admin/tech contact.
type DomainContact struct {
	DomainContactInput
	ID            string     `json:"id"`
	EmailVerified bool       `json:"emailVerified"`
	DomainCount   int32      `json:"domainCount"`
	Timestamps    Timestamps `json:"timestamps"`
}

// UpdateDomainContactResult is the contact update response.
type UpdateDomainContactResult struct {
	Contact                  *DomainContact `json:"contact"`
	RegistrantChangeRequired bool           `json:"registrantChangeRequired"`
	AffectedDomains          []string       `json:"affectedDomains"`
}

// PaymentMethod is a saved payment method.
type PaymentMethod struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Brand     string `json:"brand"`
	Last4     string `json:"last4"`
	IsDefault bool   `json:"isDefault"`
}

// --- Search and catalog ---

// CheckDomains checks live availability and prices of up to 25 names.
func (c *Client) CheckDomains(ctx context.Context, names []string) ([]DomainSearchResult, error) {
	var out struct {
		Results []DomainSearchResult `json:"results"`
	}
	err := c.do(ctx, request{method: http.MethodPost, op: "CheckDomains", path: "/v1/registrar/check",
		body: map[string]any{"names": names}, retryUnavailable: true}, &out)
	return out.Results, err
}

// ListTLDPrices returns the public TLD price list. category is an API enum
// such as TLD_CATEGORY_TECH, or "" for all.
func (c *Client) ListTLDPrices(ctx context.Context, featuredOnly bool, category string) ([]TLDPrice, error) {
	q := pageAll()
	if featuredOnly {
		q.Set("featuredOnly", "true")
	}
	if category != "" {
		q.Set("category", category)
	}
	var out struct {
		TLDs []TLDPrice `json:"tlds"`
	}
	err := c.do(ctx, request{method: http.MethodGet, op: "ListTldPrices", path: "/v1/registrar/tlds", query: q, retryUnavailable: true}, &out)
	return out.TLDs, err
}

// --- Orders ---

// CreateDomainOrder creates an order and returns its quote.
func (c *Client) CreateDomainOrder(ctx context.Context, in CreateDomainOrderInput) (*DomainOrder, error) {
	var out DomainOrder
	if err := c.do(ctx, request{method: http.MethodPost, op: "CreateDomainOrder", path: "/v1/registrar/orders", body: in}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDomainOrder returns an order.
func (c *Client) GetDomainOrder(ctx context.Context, id string) (*DomainOrder, error) {
	var out DomainOrder
	if err := c.do(ctx, request{method: http.MethodGet, op: "GetDomainOrder", path: "/v1/registrar/orders/" + url.PathEscape(id), retryUnavailable: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckoutDomainOrder authorizes the card and starts processing.
func (c *Client) CheckoutDomainOrder(ctx context.Context, id string, in CheckoutDomainOrderInput) (*CheckoutDomainOrderResult, error) {
	var out CheckoutDomainOrderResult
	if err := c.do(ctx, request{method: http.MethodPost, op: "CheckoutDomainOrder", path: "/v1/registrar/orders/" + url.PathEscape(id) + "/checkout", body: in}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelDomainOrder cancels an unpaid order.
func (c *Client) CancelDomainOrder(ctx context.Context, id, reason string) error {
	return c.do(ctx, request{method: http.MethodPost, op: "CancelDomainOrder", path: "/v1/registrar/orders/" + url.PathEscape(id) + "/cancel",
		body: map[string]string{"reason": reason}}, nil)
}

// WaitForDomainOrder polls an order until it is final. The interval starts at
// interval and grows by half up to maxInterval. On timeout the last order read
// is returned with the context error.
func (c *Client) WaitForDomainOrder(ctx context.Context, id string, interval, maxInterval time.Duration) (*DomainOrder, error) {
	var last *DomainOrder
	for {
		o, err := c.GetDomainOrder(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return last, fmt.Errorf("waiting for domain order %s: %w", id, ctx.Err())
			}
			return last, err
		}
		last = o
		if o.Final() {
			return o, nil
		}
		if err := sleep(ctx, interval); err != nil {
			return last, fmt.Errorf("waiting for domain order %s: %w", id, err)
		}
		interval = min(interval+interval/2, max(maxInterval, interval))
	}
}

// --- Registered domains ---

func domainPath(name string) string { return "/v1/registrar/domains/" + url.PathEscape(name) }

// GetRegisteredDomain returns a domain the organization holds, by name.
func (c *Client) GetRegisteredDomain(ctx context.Context, name string) (*RegisteredDomain, error) {
	var out RegisteredDomain
	if err := c.do(ctx, request{method: http.MethodGet, op: "GetRegisteredDomain", path: domainPath(name), retryUnavailable: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) putDomain(ctx context.Context, op, name, sub string, body any) (*RegisteredDomain, error) {
	var out RegisteredDomain
	if err := c.do(ctx, request{method: http.MethodPut, op: op, path: domainPath(name) + "/" + sub, body: body}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetDomainNameservers switches between NodeRings DNS (nsMode
// DOMAIN_NS_MODE_NODERINGS) and custom nameservers.
func (c *Client) SetDomainNameservers(ctx context.Context, name, nsMode string, nameservers []string) (*RegisteredDomain, error) {
	return c.putDomain(ctx, "SetDomainNameservers", name, "nameservers", map[string]any{"nsMode": nsMode, "nameservers": nameservers})
}

// SetDomainAutoRenew turns automatic renewal on or off. Turning it on needs mitConsent.
func (c *Client) SetDomainAutoRenew(ctx context.Context, name string, on bool, paymentMethodID string, mitConsent bool) (*RegisteredDomain, error) {
	body := map[string]any{"autoRenew": on, "mitConsent": mitConsent}
	if paymentMethodID != "" {
		body["paymentMethodId"] = paymentMethodID
	}
	return c.putDomain(ctx, "SetDomainAutoRenew", name, "auto-renew", body)
}

// SetDomainTransferLock locks or unlocks a domain. Unlocking needs a step-up
// token, which a service account cannot get (REAUTH_REQUIRED).
func (c *Client) SetDomainTransferLock(ctx context.Context, name string, locked bool) (*RegisteredDomain, error) {
	return c.putDomain(ctx, "SetDomainTransferLock", name, "lock", map[string]any{"locked": locked})
}

// SetDomainPrivacy turns WHOIS privacy on or off. Enabling may create an order
// to pay; its ID is returned.
func (c *Client) SetDomainPrivacy(ctx context.Context, name string, enabled bool, idempotencyKey string) (*RegisteredDomain, string, error) {
	var out struct {
		Domain  *RegisteredDomain `json:"domain"`
		OrderID string            `json:"orderId"`
	}
	err := c.do(ctx, request{method: http.MethodPut, op: "SetDomainPrivacy", path: domainPath(name) + "/privacy",
		body: map[string]any{"enabled": enabled, "idempotencyKey": idempotencyKey}}, &out)
	return out.Domain, out.OrderID, err
}

// SetDomainDNSSEC sets the DNSSEC mode (DOMAIN_DNSSEC_MODE_MANAGED or _OFF).
func (c *Client) SetDomainDNSSEC(ctx context.Context, name, mode string) (*RegisteredDomain, error) {
	return c.putDomain(ctx, "SetDomainDnssec", name, "dnssec", map[string]any{"mode": mode})
}

// UpdateDomainRegistrant changes the registrant contact. It may start a
// change-of-registrant flow (pending is true) and needs a step-up token.
func (c *Client) UpdateDomainRegistrant(ctx context.Context, name, contactID string) (*RegisteredDomain, bool, error) {
	var out struct {
		Domain                  *RegisteredDomain `json:"domain"`
		RegistrantChangePending bool              `json:"registrantChangePending"`
	}
	err := c.do(ctx, request{method: http.MethodPut, op: "UpdateDomainContacts", path: domainPath(name) + "/contacts",
		body: map[string]any{"registrantContactId": contactID}}, &out)
	return out.Domain, out.RegistrantChangePending, err
}

// --- Contacts ---

// CreateDomainContact creates a contact, validated for the given TLDs too.
func (c *Client) CreateDomainContact(ctx context.Context, in DomainContactInput, tlds []string) (*DomainContact, error) {
	var out DomainContact
	if err := c.do(ctx, request{method: http.MethodPost, op: "CreateDomainContact", path: "/v1/registrar/contacts",
		body: map[string]any{"contact": in, "tlds": tlds}}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDomainContact returns a contact.
func (c *Client) GetDomainContact(ctx context.Context, id string) (*DomainContact, error) {
	var out DomainContact
	if err := c.do(ctx, request{method: http.MethodGet, op: "GetDomainContact", path: "/v1/registrar/contacts/" + url.PathEscape(id), retryUnavailable: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateDomainContact replaces a contact's fields.
func (c *Client) UpdateDomainContact(ctx context.Context, id string, in DomainContactInput, tlds []string) (*UpdateDomainContactResult, error) {
	var out UpdateDomainContactResult
	if err := c.do(ctx, request{method: http.MethodPut, op: "UpdateDomainContact", path: "/v1/registrar/contacts/" + url.PathEscape(id),
		body: map[string]any{"contact": in, "tlds": tlds}}, &out); err != nil {
		return nil, err
	}
	if out.Contact == nil {
		return nil, notFoundErr("domain contact not found")
	}
	return &out, nil
}

// DeleteDomainContact deletes a contact no live domain uses.
func (c *Client) DeleteDomainContact(ctx context.Context, id string) error {
	return c.do(ctx, request{method: http.MethodDelete, op: "DeleteDomainContact", path: "/v1/registrar/contacts/" + url.PathEscape(id)}, nil)
}

// --- Payment methods ---

// ListPaymentMethods returns the organization's saved payment methods.
func (c *Client) ListPaymentMethods(ctx context.Context) ([]PaymentMethod, error) {
	var out struct {
		PaymentMethods []PaymentMethod `json:"paymentMethods"`
	}
	err := c.do(ctx, request{method: http.MethodGet, op: "ListPaymentMethods", path: "/v1/payment-methods", query: pageAll(), retryUnavailable: true}, &out)
	return out.PaymentMethods, err
}

// DefaultCard returns the organization's default card, or its newest card
// when none is marked default. Domains are paid by card only.
func (c *Client) DefaultCard(ctx context.Context) (*PaymentMethod, error) {
	pms, err := c.ListPaymentMethods(ctx)
	if err != nil {
		return nil, err
	}
	var first *PaymentMethod
	for i := range pms {
		if !strings.EqualFold(pms[i].Type, "card") {
			continue
		}
		if pms[i].IsDefault {
			return &pms[i], nil
		}
		if first == nil {
			first = &pms[i]
		}
	}
	if first == nil {
		return nil, fmt.Errorf("the organization has no saved card; domains are paid by card only. Add a card in the NodeRings console under Billing, or set payment_method_id")
	}
	return first, nil
}
