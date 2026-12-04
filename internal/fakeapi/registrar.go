package fakeapi

import (
	"net/http"
	"sort"
	"strings"
)

// Registrar fixtures.
const (
	// DomainTermsVersion is the current domain registration terms version.
	DomainTermsVersion = "2026-12-01"
	// DomainCardID is the organization's default card.
	DomainCardID = "3c1d0000-0000-4000-8000-000000000001"
	// DomainCard3DSID is a saved card that always needs 3-D Secure.
	DomainCard3DSID = "3c1d0000-0000-4000-8000-000000000002"
	// DomainPortalURL is the portal base in portal links.
	DomainPortalURL = "https://noderings.com"
)

// DomainNoderingsNameservers are the NodeRings DNS nameservers set on new domains.
var DomainNoderingsNameservers = []string{"ans1.nrings.io", "ans2.nrings.io"}

type registrarState struct {
	contacts map[string]map[string]any
	domains  map[string]map[string]any // by name
	orders   map[string]map[string]any
	// orderPolls counts GETs of processing orders; the second completes them.
	orderPolls map[string]int
	idem       map[string]string
	taken      map[string]bool
	// requireActionNext makes the next checkout return requires_action (user session).
	requireActionNext bool
	noCards           bool
}

func registrar(s *Server) *registrarState {
	return state(s, "registrar", func() *registrarState {
		return &registrarState{contacts: map[string]map[string]any{}, domains: map[string]map[string]any{}, orders: map[string]map[string]any{},
			orderPolls: map[string]int{}, idem: map[string]string{}, taken: map[string]bool{"taken.com": true}}
	})
}

// RequireActionOnNextCheckout makes the next domain checkout answer
// requires_action, as for a signed-in user whose card needs 3-D Secure.
func (s *Server) RequireActionOnNextCheckout() {
	s.mu.Lock()
	defer s.mu.Unlock()
	registrar(s).requireActionNext = true
}

// RemoveCards removes every saved card.
func (s *Server) RemoveCards() {
	s.mu.Lock()
	defer s.mu.Unlock()
	registrar(s).noCards = true
}

// RegisteredDomain returns a copy of a registered domain's fields, or nil.
func (s *Server) RegisteredDomain(name string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := registrar(s).domains[name]
	if d == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range d {
		out[k] = v
	}
	return out
}

// DeleteRegisteredDomainOutOfBand removes a domain as if it moved to another organization.
func (s *Server) DeleteRegisteredDomainOutOfBand(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(registrar(s).domains, name)
}

// errorInfo writes an API error with a google.rpc.ErrorInfo detail.
func errorInfo(w http.ResponseWriter, status, code int, reason, msg string, meta map[string]string) {
	writeJSON(w, status, map[string]any{"code": code, "message": msg, "details": []any{map[string]any{
		"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": reason, "domain": "registrar.noderings.com", "metadata": meta,
	}}})
}

func precondition(w http.ResponseWriter, reason, msg string, meta map[string]string) {
	errorInfo(w, 400, 9, reason, msg, meta)
}

var tldPrices = []map[string]any{
	{"tld": "com", "currency": "USD", "registerPrice": "10.46", "renewPrice": "12.50", "transferPrice": "10.46", "restorePrice": "90.00",
		"privacyPrice": "3.00", "featured": true, "minYears": 1, "maxYears": 10, "privacyAllowed": true, "dnssecAllowed": true,
		"transferSupported": true, "eligibility": "TLD_ELIGIBILITY_ANYONE", "category": "TLD_CATEGORY_GENERIC"},
	{"tld": "net", "currency": "USD", "registerPrice": "12.10", "renewPrice": "14.20", "transferPrice": "12.10", "restorePrice": "90.00",
		"privacyPrice": "3.00", "featured": true, "minYears": 1, "maxYears": 10, "privacyAllowed": true, "dnssecAllowed": true,
		"transferSupported": true, "eligibility": "TLD_ELIGIBILITY_ANYONE", "category": "TLD_CATEGORY_GENERIC"},
	{"tld": "dev", "currency": "USD", "registerPrice": "14.00", "renewPrice": "16.80", "transferPrice": "14.00", "restorePrice": "100.00",
		"privacyPrice": "", "featured": false, "minYears": 1, "maxYears": 10, "privacyAllowed": false, "dnssecAllowed": true,
		"transferSupported": true, "eligibility": "TLD_ELIGIBILITY_ANYONE", "category": "TLD_CATEGORY_TECH"},
}

func tldOf(name string) (string, map[string]any) {
	i := strings.Index(name, ".")
	if i < 0 {
		return "", nil
	}
	tld := name[i+1:]
	for _, p := range tldPrices {
		if p["tld"] == tld {
			return tld, p
		}
	}
	return tld, nil
}

func (rs *registrarState) check(name string) map[string]any {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	tld, p := tldOf(name)
	row := map[string]any{"name": name, "tld": tld, "currency": "USD", "minYears": 1, "maxYears": 10}
	switch {
	case p == nil:
		row["availability"], row["reason"] = "DOMAIN_AVAILABILITY_UNSUPPORTED", "NodeRings does not sell this extension."
	case rs.taken[name]:
		row["availability"], row["reason"] = "DOMAIN_AVAILABILITY_TAKEN", "Already registered."
	case rs.domains[name] != nil:
		row["availability"], row["reason"], row["ownedByCaller"] = "DOMAIN_AVAILABILITY_TAKEN", "Your organization holds this domain.", true
	default:
		row["availability"] = "DOMAIN_AVAILABILITY_AVAILABLE"
	}
	if p != nil {
		row["firstYearPrice"], row["renewalPrice"], row["transferPrice"], row["privacyPrice"] = p["registerPrice"], p["renewPrice"], p["transferPrice"], p["privacyPrice"]
		row["privacyAllowed"], row["dnssecAllowed"] = p["privacyAllowed"], p["dnssecAllowed"]
	}
	return row
}

func (rs *registrarState) contactUses(id string) int {
	n := 0
	for _, d := range rs.domains {
		if d["registrantContactId"] == id {
			n++
		}
	}
	return n
}

func (rs *registrarState) contact(id string) map[string]any {
	c := rs.contacts[id]
	if c == nil {
		return nil
	}
	c["domainCount"] = rs.contactUses(id)
	return c
}

func (s *Server) registrarHandler(w http.ResponseWriter, r *http.Request, p []string) {
	rs := registrar(s)
	switch {
	case len(p) == 3 && p[2] == "check" && r.Method == http.MethodPost:
		var in struct{ Names []string }
		if !decode(w, r, &in) {
			return
		}
		if len(in.Names) == 0 || len(in.Names) > 25 {
			apiError(w, 400, 3, "names: between 1 and 25 names")
			return
		}
		out := []any{}
		for _, n := range in.Names {
			out = append(out, rs.check(n))
		}
		writeJSON(w, 200, map[string]any{"results": out})

	case len(p) == 3 && p[2] == "tlds" && r.Method == http.MethodGet:
		q := r.URL.Query()
		out := []any{}
		for _, t := range tldPrices {
			if q.Get("featuredOnly") == "true" && t["featured"] != true {
				continue
			}
			if c := q.Get("category"); c != "" && c != t["category"] {
				continue
			}
			out = append(out, t)
		}
		writeJSON(w, 200, map[string]any{"tlds": out, "totalCount": len(out)})

	case len(p) >= 3 && p[2] == "contacts":
		s.registrarContacts(w, r, p)
	case len(p) >= 3 && p[2] == "orders":
		s.registrarOrders(w, r, p)
	case len(p) >= 4 && p[2] == "domains":
		s.registrarDomains(w, r, p)
	default:
		apiError(w, 404, 5, "Not Found")
	}
}

func (s *Server) registrarContacts(w http.ResponseWriter, r *http.Request, p []string) {
	rs := registrar(s)
	fill := func(c map[string]any, in map[string]any) bool {
		for _, f := range []string{"firstName", "lastName", "email", "phone", "street", "city", "country"} {
			if v, _ := in[f].(string); v == "" {
				apiError(w, 400, 3, "contact."+f+": value is required")
				return false
			}
		}
		for k, v := range in {
			c[k] = v
		}
		if c["kind"] == nil || c["kind"] == "" {
			c["kind"] = "DOMAIN_CONTACT_KIND_INDIVIDUAL"
		}
		return true
	}
	switch {
	case len(p) == 3 && r.Method == http.MethodPost:
		var in struct{ Contact map[string]any }
		if !decode(w, r, &in) {
			return
		}
		id := s.id()
		c := map[string]any{"id": id, "organizationId": OrgID, "emailVerified": false,
			"timestamps": map[string]any{"createTime": now(), "updateTime": now()}}
		if !fill(c, in.Contact) {
			return
		}
		rs.contacts[id] = c
		writeJSON(w, 200, rs.contact(id))
	case len(p) == 4 && r.Method == http.MethodGet:
		if c := rs.contact(p[3]); c != nil {
			writeJSON(w, 200, c)
			return
		}
		notFound(w, "Domain contact")
	case len(p) == 4 && r.Method == http.MethodPut:
		c := rs.contacts[p[3]]
		if c == nil {
			notFound(w, "Domain contact")
			return
		}
		var in struct{ Contact map[string]any }
		if !decode(w, r, &in) {
			return
		}
		identity := func(m map[string]any) string {
			return strings.Join([]string{str(m["firstName"]), str(m["lastName"]), str(m["organization"]), str(m["email"])}, "|")
		}
		before := identity(c)
		next := map[string]any{}
		for k, v := range c {
			next[k] = v
		}
		for _, f := range []string{"label", "organization", "phoneExt", "fax", "street2", "state", "postalCode", "vatId", "extensionData"} {
			delete(next, f)
		}
		if !fill(next, in.Contact) {
			return
		}
		rs.contacts[p[3]] = next
		affected := []string{}
		if identity(next) != before {
			for name, d := range rs.domains {
				if d["registrantContactId"] == p[3] {
					affected = append(affected, name)
				}
			}
			sort.Strings(affected)
		}
		writeJSON(w, 200, map[string]any{"contact": rs.contact(p[3]), "registrantChangeRequired": len(affected) > 0, "affectedDomains": affected})
	case len(p) == 4 && r.Method == http.MethodDelete:
		if rs.contacts[p[3]] == nil {
			notFound(w, "Domain contact")
			return
		}
		if rs.contactUses(p[3]) > 0 {
			apiError(w, 400, 9, "This contact is used by live domains. Choose another contact for them first.")
			return
		}
		delete(rs.contacts, p[3])
		writeJSON(w, 200, map[string]any{"success": true})
	default:
		apiError(w, 404, 5, "Not Found")
	}
}

func str(v any) string { s, _ := v.(string); return s }

func (s *Server) registrarOrders(w http.ResponseWriter, r *http.Request, p []string) {
	rs := registrar(s)
	switch {
	case len(p) == 3 && r.Method == http.MethodPost:
		var in struct {
			Items          []map[string]any
			IdempotencyKey string
			ContactID      string
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in.IdempotencyKey) < 8 {
			apiError(w, 400, 3, "idempotency_key: value length must be at least 8 characters")
			return
		}
		if id, ok := rs.idem[in.IdempotencyKey]; ok {
			writeJSON(w, 200, rs.orders[id])
			return
		}
		if len(in.Items) == 0 {
			apiError(w, 400, 3, "items: at least 1 item")
			return
		}
		items := []any{}
		for _, it := range in.Items {
			name := strings.ToLower(str(it["domainName"]))
			contact := str(it["contactId"])
			if contact == "" {
				contact = in.ContactID
			}
			if contact != "" && rs.contacts[contact] == nil {
				notFound(w, "Domain contact")
				return
			}
			chk := rs.check(name)
			years, _ := it["years"].(float64)
			if years == 0 {
				years = 1
			}
			item := map[string]any{"id": s.id(), "kind": it["kind"], "domainName": name, "tld": chk["tld"], "years": int(years),
				"availability": chk["availability"], "unavailableReason": chk["reason"], "contactId": contact,
				"nsMode": it["nsMode"], "nameservers": it["nameservers"], "dnssec": it["dnssec"] == true,
				"whoisPrivacy": it["whoisPrivacy"] == true, "autoRenew": it["autoRenew"] == nil || it["autoRenew"] == true,
				"state": "DOMAIN_ORDER_ITEM_STATE_PENDING", "sellPrice": chk["firstYearPrice"], "currency": "USD"}
			items = append(items, item)
		}
		o := rs.newOrder(s, items)
		rs.idem[in.IdempotencyKey] = str(o["id"])
		writeJSON(w, 200, o)

	case len(p) == 4 && r.Method == http.MethodGet:
		o := rs.orders[p[3]]
		if o == nil {
			notFound(w, "Domain order")
			return
		}
		if o["state"] == "DOMAIN_ORDER_STATE_PROCESSING" {
			rs.orderPolls[p[3]]++
			if rs.orderPolls[p[3]] >= 2 {
				rs.complete(s, o)
			}
		}
		writeJSON(w, 200, o)

	case len(p) == 5 && p[4] == "checkout" && r.Method == http.MethodPost:
		o := rs.orders[p[3]]
		if o == nil {
			notFound(w, "Domain order")
			return
		}
		var in struct {
			PaymentMethodID, IdempotencyKey, AcceptTermsVersion string
			MitConsent                                          bool
		}
		if !decode(w, r, &in) {
			return
		}
		if in.PaymentMethodID == "" || len(in.IdempotencyKey) < 8 || in.AcceptTermsVersion == "" {
			apiError(w, 400, 3, "payment_method_id, idempotency_key and accept_terms_version are required")
			return
		}
		if o["state"] != "DOMAIN_ORDER_STATE_QUOTED" {
			apiError(w, 400, 9, "This order was already paid or closed.")
			return
		}
		if in.AcceptTermsVersion != DomainTermsVersion {
			precondition(w, "TERMS_NOT_ACCEPTED", "Accept the current Domain Registration Terms to continue.", map[string]string{"terms_version": DomainTermsVersion})
			return
		}
		mit := false
		for _, item := range orderItems(o) {
			if item["autoRenew"] == true {
				mit = true
			}
			if item["kind"] == "DOMAIN_ORDER_ITEM_KIND_REGISTER" && item["contactId"] == "" {
				precondition(w, "CONTACT_REQUIRED", "Choose a registrant contact for every domain.", map[string]string{"domain": str(item["domainName"])})
				return
			}
			if item["availability"] != "DOMAIN_AVAILABILITY_AVAILABLE" && item["kind"] == "DOMAIN_ORDER_ITEM_KIND_REGISTER" {
				precondition(w, "NAME_UNAVAILABLE", str(item["domainName"])+" is no longer available.", map[string]string{"domain": str(item["domainName"])})
				return
			}
		}
		if mit && !in.MitConsent {
			precondition(w, "MIT_CONSENT_REQUIRED", "Allow automatic renewal charges, or turn auto-renew off for these domains.", nil)
			return
		}
		switch in.PaymentMethodID {
		case DomainCardID:
		case DomainCard3DSID:
			link := DomainPortalURL + "/domains/checkout/" + str(o["id"])
			precondition(w, "REQUIRES_PORTAL_VERIFICATION", "This card needs verification. Finish the purchase in the portal: "+link, map[string]string{"portal_url": link})
			return
		default:
			notFound(w, "Payment method")
			return
		}
		o["paymentMethodId"] = in.PaymentMethodID
		o["mitConsent"] = in.MitConsent
		if rs.requireActionNext {
			rs.requireActionNext = false
			o["state"] = "DOMAIN_ORDER_STATE_AWAITING_PAYMENT"
			writeJSON(w, 200, map[string]any{"state": o["state"], "order": o, "requiresAction": true, "clientSecret": "pi_x_secret_y", "paymentIntentId": "pi_x"})
			return
		}
		o["state"] = "DOMAIN_ORDER_STATE_PROCESSING"
		writeJSON(w, 200, map[string]any{"state": o["state"], "order": o, "requiresAction": false, "paymentIntentId": "pi_1"})

	case len(p) == 5 && p[4] == "cancel" && r.Method == http.MethodPost:
		o := rs.orders[p[3]]
		if o == nil {
			notFound(w, "Domain order")
			return
		}
		o["state"] = "DOMAIN_ORDER_STATE_CANCELED"
		writeJSON(w, 200, o)
	default:
		apiError(w, 404, 5, "Not Found")
	}
}

func (rs *registrarState) newOrder(s *Server, items []any) map[string]any {
	id := s.id()
	o := map[string]any{"id": id, "organizationId": OrgID, "state": "DOMAIN_ORDER_STATE_QUOTED", "currency": "USD", "total": "10.46",
		"items": items, "termsVersion": DomainTermsVersion, "quoteExpiresAt": "2026-11-23T12:15:00Z"}
	rs.orders[id] = o
	return o
}

// complete finishes a processing order. Names starting with "fail-" are
// rejected by the registry.
func (rs *registrarState) complete(s *Server, o map[string]any) {
	ok, failed := 0, 0
	for _, item := range orderItems(o) {
		name := str(item["domainName"])
		if strings.HasPrefix(name, "fail-") {
			item["state"] = "DOMAIN_ORDER_ITEM_STATE_FAILED"
			item["failureCode"] = "registry_rejected"
			item["failureMessage"] = "The registry rejected " + name + ". Nothing was charged for it."
			failed++
			continue
		}
		item["state"] = "DOMAIN_ORDER_ITEM_STATE_SUCCEEDED"
		ok++
		switch item["kind"] {
		case "DOMAIN_ORDER_ITEM_KIND_REGISTER":
			nsMode := str(item["nsMode"])
			if nsMode == "" || nsMode == "DOMAIN_NS_MODE_UNSPECIFIED" {
				nsMode = "DOMAIN_NS_MODE_NODERINGS"
			}
			ns := DomainNoderingsNameservers
			if nsMode == "DOMAIN_NS_MODE_CUSTOM" {
				ns = toStrings(item["nameservers"])
			}
			dnssec := "DOMAIN_DNSSEC_MODE_OFF"
			if item["dnssec"] == true {
				dnssec = "DOMAIN_DNSSEC_MODE_MANAGED"
			}
			id := s.id()
			d := map[string]any{"id": id, "name": name, "tld": item["tld"], "organizationId": OrgID, "state": "REGISTERED_DOMAIN_STATE_ACTIVE",
				"holds": []any{}, "registrarName": "Openprovider", "registeredAt": now(), "expiresAt": "2027-11-23T12:00:00Z",
				"renewBy": "2027-11-22T12:00:00Z", "autoRenew": item["autoRenew"], "transferLock": true,
				"whoisPrivacy": item["whoisPrivacy"], "nsMode": nsMode, "nameservers": ns,
				"dnssec":              map[string]any{"mode": dnssec, "status": "DOMAIN_DNSSEC_STATUS_UNSIGNED"},
				"registrantContactId": item["contactId"], "registrantDisplayName": "Ada Lovelace"}
			if nsMode == "DOMAIN_NS_MODE_NODERINGS" {
				d["dnsZoneId"] = s.id()
			}
			if dnssec == "DOMAIN_DNSSEC_MODE_MANAGED" {
				d["dnssec"] = map[string]any{"mode": dnssec, "status": "DOMAIN_DNSSEC_STATUS_PENDING"}
			}
			item["registeredDomainId"] = id
			rs.domains[name] = d
		case "DOMAIN_ORDER_ITEM_KIND_PRIVACY":
			if d := rs.domains[name]; d != nil {
				d["whoisPrivacy"] = true
			}
		}
	}
	switch {
	case failed == 0:
		o["state"] = "DOMAIN_ORDER_STATE_COMPLETED"
	case ok == 0:
		o["state"] = "DOMAIN_ORDER_STATE_FAILED"
		o["failureMessage"] = "No domain in this order could be registered. Nothing was charged."
	default:
		o["state"] = "DOMAIN_ORDER_STATE_PARTIALLY_COMPLETED"
	}
}

func orderItems(o map[string]any) []map[string]any {
	var out []map[string]any
	l, _ := o["items"].([]any)
	for _, it := range l {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func toStrings(v any) []string {
	out := []string{}
	if l, ok := v.([]any); ok {
		for _, x := range l {
			out = append(out, str(x))
		}
	}
	return out
}

func (s *Server) registrarDomains(w http.ResponseWriter, r *http.Request, p []string) {
	rs := registrar(s)
	d := rs.domains[p[3]]
	if d == nil {
		notFound(w, "Domain")
		return
	}
	var in map[string]any
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		if !decode(w, r, &in) {
			return
		}
	}
	sub := ""
	if len(p) == 5 {
		sub = p[4]
	}
	switch {
	case sub == "" && r.Method == http.MethodGet:
		writeJSON(w, 200, d)
	case sub == "nameservers" && r.Method == http.MethodPut:
		switch in["nsMode"] {
		case "DOMAIN_NS_MODE_NODERINGS":
			d["nsMode"], d["nameservers"] = "DOMAIN_NS_MODE_NODERINGS", DomainNoderingsNameservers
			if d["dnsZoneId"] == nil {
				d["dnsZoneId"] = s.id()
			}
		case "DOMAIN_NS_MODE_CUSTOM":
			ns := toStrings(in["nameservers"])
			if len(ns) < 2 || len(ns) > 13 {
				precondition(w, "INVALID_NAMESERVERS", "Enter between 2 and 13 nameservers.", nil)
				return
			}
			d["nsMode"], d["nameservers"] = "DOMAIN_NS_MODE_CUSTOM", ns
			d["dnssec"] = map[string]any{"mode": "DOMAIN_DNSSEC_MODE_OFF", "status": "DOMAIN_DNSSEC_STATUS_UNSIGNED"}
		default:
			apiError(w, 400, 3, "ns_mode: value must be one of the defined enum values")
			return
		}
		writeJSON(w, 200, d)
	case sub == "auto-renew" && r.Method == http.MethodPut:
		on := in["autoRenew"] == true
		if on && in["mitConsent"] != true {
			precondition(w, "MIT_CONSENT_REQUIRED", "Allow automatic renewal charges to turn auto-renew on.", nil)
			return
		}
		d["autoRenew"] = on
		if pm := str(in["paymentMethodId"]); pm != "" {
			d["renewalPaymentMethodId"] = pm
		}
		writeJSON(w, 200, d)
	case sub == "lock" && r.Method == http.MethodPut:
		if in["locked"] != true && str(in["reauthToken"]) == "" {
			errorInfo(w, 403, 7, "REAUTH_REQUIRED", "Confirm it's you to unlock this domain.", nil)
			return
		}
		d["transferLock"] = in["locked"] == true
		writeJSON(w, 200, d)
	case sub == "privacy" && r.Method == http.MethodPut:
		if in["enabled"] != true {
			d["whoisPrivacy"] = false
			writeJSON(w, 200, map[string]any{"domain": d})
			return
		}
		if d["whoisPrivacy"] == true {
			writeJSON(w, 200, map[string]any{"domain": d})
			return
		}
		key := str(in["idempotencyKey"])
		if key == "" {
			precondition(w, "PRIVACY_PURCHASE_REQUIRED", "WHOIS privacy is a paid add-on.", nil)
			return
		}
		id, ok := rs.idem[key]
		if !ok {
			o := rs.newOrder(s, []any{map[string]any{"id": s.id(), "kind": "DOMAIN_ORDER_ITEM_KIND_PRIVACY", "domainName": d["name"],
				"availability": "DOMAIN_AVAILABILITY_AVAILABLE", "state": "DOMAIN_ORDER_ITEM_STATE_PENDING", "autoRenew": false, "contactId": d["registrantContactId"]}})
			id = str(o["id"])
			rs.idem[key] = id
		}
		writeJSON(w, 200, map[string]any{"domain": d, "orderId": id})
	case sub == "dnssec" && r.Method == http.MethodPut:
		switch in["mode"] {
		case "DOMAIN_DNSSEC_MODE_MANAGED":
			if d["nsMode"] != "DOMAIN_NS_MODE_NODERINGS" {
				precondition(w, "DNSSEC_INVALID", "Managed DNSSEC needs NodeRings DNS.", nil)
				return
			}
			d["dnssec"] = map[string]any{"mode": "DOMAIN_DNSSEC_MODE_MANAGED", "status": "DOMAIN_DNSSEC_STATUS_PENDING"}
		case "DOMAIN_DNSSEC_MODE_OFF":
			d["dnssec"] = map[string]any{"mode": "DOMAIN_DNSSEC_MODE_OFF", "status": "DOMAIN_DNSSEC_STATUS_UNSIGNED"}
		default:
			precondition(w, "DNSSEC_INVALID", "Unsupported DNSSEC mode.", nil)
			return
		}
		writeJSON(w, 200, d)
	case sub == "contacts" && r.Method == http.MethodPut:
		if c := str(in["registrantContactId"]); c != "" && c != d["registrantContactId"] && str(in["reauthToken"]) == "" {
			errorInfo(w, 403, 7, "REAUTH_REQUIRED", "Confirm it's you to change the registrant.", nil)
			return
		}
		writeJSON(w, 200, map[string]any{"domain": d})
	default:
		apiError(w, 404, 5, "Not Found")
	}
}

func init() {
	register(func(s *Server, w http.ResponseWriter, r *http.Request, p []string) bool {
		switch {
		case len(p) >= 3 && p[0] == "v1" && p[1] == "registrar":
			s.registrarHandler(w, r, p)
		case len(p) == 2 && p[0] == "v1" && p[1] == "payment-methods" && r.Method == http.MethodGet:
			if registrar(s).noCards {
				writeJSON(w, 200, map[string]any{"paymentMethods": []any{}, "totalCount": 0})
				return true
			}
			writeJSON(w, 200, map[string]any{"paymentMethods": []any{
				map[string]any{"id": DomainCard3DSID, "type": "card", "brand": "visa", "last4": "3155", "isDefault": false},
				map[string]any{"id": DomainCardID, "type": "card", "brand": "visa", "last4": "4242", "isDefault": true},
			}, "totalCount": 2})
		default:
			return false
		}
		return true
	})
}
