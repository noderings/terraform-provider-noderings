// Package domain implements domain name registration: registered domains,
// registrant contacts, availability and TLD prices.
package domain

import (
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/noderings/terraform-provider-noderings/internal/client"
	"github.com/noderings/terraform-provider-noderings/internal/framework"
)

// Resources lists this package's resources.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{NewDomainResource, NewContactResource}
}

// DataSources lists this package's data sources.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{NewDomainDataSource, NewAvailabilityDataSource, NewTLDPricesDataSource}
}

// PortalURL is the NodeRings console, where a person finishes what the API
// does not allow a service account to do.
const PortalURL = "https://noderings.com"

// PollInterval and MaxPollInterval pace order polling. Tests lower them.
var (
	PollInterval    = 2 * time.Second
	MaxPollInterval = 30 * time.Second
	// CreateTimeout bounds waiting for a registration to finish.
	CreateTimeout = 30 * time.Minute
)

var domainNameRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

const (
	nsModeNodeRings = "DOMAIN_NS_MODE_NODERINGS"
	nsModeCustom    = "DOMAIN_NS_MODE_CUSTOM"
	dnssecManaged   = "DOMAIN_DNSSEC_MODE_MANAGED"
	dnssecOff       = "DOMAIN_DNSSEC_MODE_OFF"
)

func portalDomainLink(name string) string { return PortalURL + "/organization/domains/" + name }

var (
	_ resource.Resource                   = &domainResource{}
	_ resource.ResourceWithImportState    = &domainResource{}
	_ resource.ResourceWithValidateConfig = &domainResource{}
	_ resource.ResourceWithModifyPlan     = &domainResource{}
)

// NewDomainResource returns the noderings_domain resource.
func NewDomainResource() resource.Resource { return &domainResource{} }

type domainResource struct{ client *client.Client }

type domainModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Years               types.Int64  `tfsdk:"years"`
	RegistrantContactID types.String `tfsdk:"registrant_contact_id"`
	AcceptTermsVersion  types.String `tfsdk:"accept_terms_version"`
	MitConsent          types.Bool   `tfsdk:"mit_consent"`
	PaymentMethodID     types.String `tfsdk:"payment_method_id"`
	AutoRenew           types.Bool   `tfsdk:"auto_renew"`
	UseNodeRingsDNS     types.Bool   `tfsdk:"use_noderings_dns"`
	Nameservers         types.List   `tfsdk:"nameservers"`
	DNSSEC              types.Bool   `tfsdk:"dnssec"`
	TransferLock        types.Bool   `tfsdk:"transfer_lock"`
	Privacy             types.Bool   `tfsdk:"privacy"`
	OrderID             types.String `tfsdk:"order_id"`
	TLD                 types.String `tfsdk:"tld"`
	State               types.String `tfsdk:"state"`
	Holds               types.List   `tfsdk:"holds"`
	RegistrarName       types.String `tfsdk:"registrar_name"`
	RegisteredAt        types.String `tfsdk:"registered_at"`
	ExpiresAt           types.String `tfsdk:"expires_at"`
	RenewBy             types.String `tfsdk:"renew_by"`
	DNSZoneID           types.String `tfsdk:"dns_zone_id"`
	DNSSECStatus        types.String `tfsdk:"dnssec_status"`
}

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A domain name registered through NodeRings.\n\n" +
			"Creating this resource **buys the domain**: the provider creates a domain order and pays it with a saved card " +
			"(`payment_method_id`, or the organization's default card), then waits until the registry confirms the registration. " +
			"Domains are paid by card only; account credit and coupons never apply. Registration fees are not refundable.\n\n" +
			"Cards that need 3-D Secure cannot be confirmed by Terraform: the apply fails with a link to the NodeRings console, " +
			"where you finish the purchase. Then bring the domain under Terraform with `terraform import`.\n\n" +
			"**Destroying this resource does not delete the domain.** It turns auto-renew off and removes the domain from the " +
			"Terraform state; the domain stays registered in your organization until it expires. Add " +
			"`lifecycle { prevent_destroy = true }` to guard against that by accident. Delete a domain in the console.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "The domain name.", PlanModifiers: keep},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Domain name to register, for example `example.com`, in lower case without a trailing dot. Changing it registers another domain.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.RegexMatches(domainNameRE, "must be a lower-case domain name such as example.com")},
			},
			"years": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(1),
				MarkdownDescription: "Registration term in years (1-10, within the TLD's limits). Used only when registering; changing it later does nothing. Renew in the console or with the CLI. Defaults to `1`.",
				Validators:          []validator.Int64{int64validator.Between(1, 10)},
			},
			"registrant_contact_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "ID of the `noderings_domain_contact` that owns the domain. Changing the registrant of a registered domain needs the account owner to confirm in the console, so the provider cannot do it.",
				Validators:          []validator.String{framework.UUID()},
			},
			"accept_terms_version": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Version of the NodeRings Domain Registration Terms you accept, for example `2026-12-01`. There is no implicit acceptance: when the terms change, the purchase fails and the error names the current version to review and set here.",
			},
			"mit_consent": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Consent to NodeRings charging the card automatically to renew the domain before it expires. Required (`true`) when `auto_renew` is on.",
			},
			"payment_method_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Saved card to pay with and to charge renewals to. Defaults to the organization's default card.",
			},
			"auto_renew": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Renew automatically before expiry, charged to the card. Needs `mit_consent = true`. Defaults to `true`.",
			},
			"use_noderings_dns": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Use NodeRings DNS: a DNS zone is created for the domain (see `dns_zone_id`) and the NodeRings nameservers are set. Set `false` with `nameservers` to use other nameservers. Defaults to `true`.",
			},
			"nameservers": schema.ListAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				MarkdownDescription: "Custom nameservers (2-13 host names) when `use_noderings_dns` is `false`. With NodeRings DNS this shows the NodeRings nameservers.",
				Validators:          []validator.List{listvalidator.SizeBetween(2, 13)},
			},
			"dnssec": schema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Sign the zone and publish DNSSEC keys at the registry (NodeRings DNS only). When unset, NodeRings' default applies.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"transfer_lock": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Registrar transfer lock. Unlocking needs the account owner to confirm in the console, so the provider can only turn it on. Defaults to `true`.",
			},
			"privacy": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "WHOIS privacy, a paid add-on where the TLD allows it. Turning it on later buys it with the same card. Defaults to `false`.",
			},
			"order_id":       schema.StringAttribute{Computed: true, MarkdownDescription: "ID of the order that registered the domain.", PlanModifiers: keep},
			"tld":            schema.StringAttribute{Computed: true, MarkdownDescription: "Top-level domain, for example `com`.", PlanModifiers: keep},
			"state":          schema.StringAttribute{Computed: true, MarkdownDescription: "Lifecycle state, for example `registering`, `active`, `expired` or `redemption`."},
			"holds":          schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Holds that block changes, for example `verification` or `unpaid`."},
			"registrar_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Sponsoring registrar.", PlanModifiers: keep},
			"registered_at":  schema.StringAttribute{Computed: true, MarkdownDescription: "Registration time (RFC 3339).", PlanModifiers: keep},
			"expires_at":     schema.StringAttribute{Computed: true, MarkdownDescription: "Expiry time at the registry (RFC 3339)."},
			"renew_by":       schema.StringAttribute{Computed: true, MarkdownDescription: "Time the domain stops working if not renewed (RFC 3339)."},
			"dns_zone_id":    schema.StringAttribute{Computed: true, MarkdownDescription: "NodeRings DNS zone of the domain, if any. Manage its records with `noderings_dns_record` (do not also manage the zone with `noderings_dns_zone`)."},
			"dnssec_status":  schema.StringAttribute{Computed: true, MarkdownDescription: "`unsigned`, `pending`, `active`, `mismatch` or `disabling`."},
		},
	}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFromResource(req, resp)
}

func (r *domainResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg domainModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	autoRenew := cfg.AutoRenew.IsNull() || cfg.AutoRenew.ValueBool()
	if !cfg.AutoRenew.IsUnknown() && !cfg.MitConsent.IsUnknown() && autoRenew && !cfg.MitConsent.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("mit_consent"), "Consent to automatic renewal charges",
			"auto_renew is on, so NodeRings will charge the card to renew the domain. Set mit_consent = true to allow that, or set auto_renew = false.")
	}
	useNR := cfg.UseNodeRingsDNS.IsNull() || cfg.UseNodeRingsDNS.ValueBool()
	if cfg.UseNodeRingsDNS.IsUnknown() || cfg.Nameservers.IsUnknown() {
		return
	}
	switch {
	case useNR && !cfg.Nameservers.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("nameservers"), "Nameservers need use_noderings_dns = false",
			"Set use_noderings_dns = false to use your own nameservers, or remove nameservers to use NodeRings DNS.")
	case !useNR && cfg.Nameservers.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("nameservers"), "Nameservers required",
			"With use_noderings_dns = false, list 2 to 13 nameservers.")
	case !useNR && !cfg.DNSSEC.IsUnknown() && cfg.DNSSEC.ValueBool():
		resp.Diagnostics.AddAttributeError(path.Root("dnssec"), "DNSSEC needs NodeRings DNS",
			"The provider manages DNSSEC only for domains on NodeRings DNS. Remove dnssec or set use_noderings_dns = true.")
	}
}

// ModifyPlan keeps the nameservers known when NodeRings DNS stays on, and
// marks them unknown when switching to NodeRings DNS.
func (r *domainResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !plan.Nameservers.IsUnknown() {
		return
	}
	if req.State.Raw.IsNull() {
		return
	}
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.UseNodeRingsDNS.ValueBool() && state.UseNodeRingsDNS.ValueBool() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("nameservers"), state.Nameservers)...)
	}
}

func newKey(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%x", prefix, b)
}

func (r *domainResource) card(ctx context.Context, configured types.String) (string, error) {
	if id := configured.ValueString(); id != "" {
		return id, nil
	}
	pm, err := r.client.DefaultCard(ctx)
	if err != nil {
		return "", err
	}
	return pm.ID, nil
}

// payOrder checks an order out with a card and waits until it is final.
// It returns the final order, or the last order read and an error.
func payOrder(ctx context.Context, c *client.Client, orderID, card, terms string, mit bool) (*client.DomainOrder, error) {
	res, err := c.CheckoutDomainOrder(ctx, orderID, client.CheckoutDomainOrderInput{
		PaymentMethodID: card, IdempotencyKey: "tf-checkout-" + orderID, AcceptTermsVersion: terms, MitConsent: mit,
	})
	if err != nil {
		return nil, checkoutError(err)
	}
	if res.RequiresAction {
		link := PortalURL + "/domains/checkout/" + orderID
		return nil, fmt.Errorf("the card needs 3-D Secure verification, which Terraform cannot complete. Finish the purchase in the NodeRings console: %s\n\n"+
			"Once the domain is registered, add it to Terraform with terraform import. To avoid this, pay with a card that does not ask for verification (payment_method_id)", link)
	}
	return c.WaitForDomainOrder(ctx, orderID, PollInterval, MaxPollInterval)
}

func checkoutError(err error) error {
	switch client.ErrorReason(err) {
	case client.ReasonRequiresPortalVerification:
		link := client.ErrorMetadata(err, "portal_url")
		return fmt.Errorf("the card needs 3-D Secure verification, which Terraform cannot complete. Finish the purchase in the NodeRings console: %s\n\n"+
			"Once the domain is registered, add it to Terraform with terraform import. To avoid this, pay with a card that does not ask for verification (payment_method_id).\n\nAPI error: %w", link, err)
	case client.ReasonTermsNotAccepted:
		v := client.ErrorMetadata(err, "terms_version")
		return fmt.Errorf("accept_terms_version is not the current Domain Registration Terms version. Review the terms (%s/legal/domain-terms) and set accept_terms_version = %q.\n\nAPI error: %w", PortalURL, v, err)
	}
	return err
}

// orderFailure describes failed items of a final order, or "" when every item succeeded.
func orderFailure(o *client.DomainOrder) string {
	var lines []string
	for _, it := range o.Items {
		if it.State == "DOMAIN_ORDER_ITEM_STATE_FAILED" || it.State == "DOMAIN_ORDER_ITEM_STATE_CANCELED" {
			msg := it.FailureMessage
			if msg == "" {
				msg = it.FailureCode
			}
			lines = append(lines, it.DomainName+": "+msg)
		}
	}
	if len(lines) == 0 && o.State != "DOMAIN_ORDER_STATE_COMPLETED" {
		msg := o.FailureMessage
		if msg == "" {
			msg = "the order ended in state " + framework.TrimEnum(o.State, "DOMAIN_ORDER_STATE_")
		}
		lines = append(lines, msg)
	}
	return strings.Join(lines, "\n")
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.Name.ValueString()
	card, err := r.card(ctx, plan.PaymentMethodID)
	if err != nil {
		resp.Diagnostics.AddError("No card to pay for the domain", err.Error())
		return
	}
	item := client.DomainOrderItemInput{
		Kind: "DOMAIN_ORDER_ITEM_KIND_REGISTER", DomainName: name, Years: int32(plan.Years.ValueInt64()),
		WhoisPrivacy: plan.Privacy.ValueBoolPointer(), AutoRenew: plan.AutoRenew.ValueBoolPointer(),
		ContactID: plan.RegistrantContactID.ValueString(), NsMode: nsModeNodeRings,
	}
	if !plan.UseNodeRingsDNS.ValueBool() {
		item.NsMode = nsModeCustom
		resp.Diagnostics.Append(plan.Nameservers.ElementsAs(ctx, &item.Nameservers, false)...)
	}
	if !plan.DNSSEC.IsUnknown() && !plan.DNSSEC.IsNull() {
		item.DNSSEC = plan.DNSSEC.ValueBoolPointer()
	}
	order, err := r.client.CreateDomainOrder(ctx, client.CreateDomainOrderInput{
		Items: []client.DomainOrderItemInput{item}, IdempotencyKey: newKey("tf-domain"), ContactID: item.ContactID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating domain order", err.Error())
		return
	}
	for _, it := range order.Items {
		if it.Availability != "" && it.Availability != "DOMAIN_AVAILABILITY_AVAILABLE" {
			_ = r.client.CancelDomainOrder(ctx, order.ID, "not available")
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Domain not available",
				fmt.Sprintf("%s cannot be registered (%s). %s", it.DomainName, framework.TrimEnum(it.Availability, "DOMAIN_AVAILABILITY_"), it.UnavailableReason))
			return
		}
	}

	wctx, cancel := context.WithTimeout(ctx, CreateTimeout)
	defer cancel()
	final, err := payOrder(wctx, r.client, order.ID, card, plan.AcceptTermsVersion.ValueString(), plan.MitConsent.ValueBool())
	if err != nil && final == nil {
		resp.Diagnostics.AddError("Error paying for domain "+name, err.Error())
		return
	}
	plan.ID = types.StringValue(name)
	plan.OrderID = types.StringValue(order.ID)
	if err != nil {
		// Paid, still processing (slow registry or manual review). Keep it in
		// state so a later apply does not order the name again.
		resp.Diagnostics.AddWarning("Domain registration still in progress",
			fmt.Sprintf("The order for %s is paid and %s at the registry; the provider stopped waiting (%v). The domain is kept in the state; "+
				"run terraform apply or refresh later to see the result. Follow it in the console: %s",
				name, framework.TrimEnum(final.State, "DOMAIN_ORDER_STATE_"), err, PortalURL+"/domains/checkout/"+order.ID))
	} else if msg := orderFailure(final); msg != "" {
		resp.Diagnostics.AddError("Domain registration failed", msg+"\n\nNothing was charged for a domain that was not registered.")
		return
	}

	d, err := r.client.GetRegisteredDomain(ctx, name)
	switch {
	case client.IsNotFound(err):
		setPending(&plan)
	case err != nil:
		resp.Diagnostics.AddError("Error reading registered domain", err.Error())
		setPending(&plan)
	default:
		r.reconcileAfterCreate(ctx, &plan, d, &resp.Diagnostics)
		setDomain(ctx, &plan, d, &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// reconcileAfterCreate applies settings the order does not carry (an
// explicit transfer_lock = false fails with a clear error).
func (r *domainResource) reconcileAfterCreate(ctx context.Context, plan *domainModel, d *client.RegisteredDomain, diags *diag.Diagnostics) {
	if plan.TransferLock.ValueBool() != d.TransferLock {
		nd, err := r.client.SetDomainTransferLock(ctx, d.Name, plan.TransferLock.ValueBool())
		if err != nil {
			diags.AddError("Error setting the transfer lock", reauthHint(err, d.Name, "unlock the domain"))
			return
		}
		*d = *nd
	}
}

// setPending fills computed attributes while the domain row does not exist yet.
func setPending(m *domainModel) {
	m.TLD = types.StringValue(m.Name.ValueString()[strings.Index(m.Name.ValueString(), ".")+1:])
	m.State = types.StringValue("registering")
	m.Holds = types.ListValueMust(types.StringType, nil)
	for _, s := range []*types.String{&m.RegistrarName, &m.RegisteredAt, &m.ExpiresAt, &m.RenewBy, &m.DNSZoneID, &m.DNSSECStatus} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}
	if m.Nameservers.IsUnknown() {
		m.Nameservers = types.ListValueMust(types.StringType, nil)
	}
	if m.DNSSEC.IsUnknown() {
		m.DNSSEC = types.BoolNull()
	}
}

func reauthHint(err error, name, what string) string {
	if client.ErrorReason(err) == client.ReasonReauthRequired {
		return fmt.Sprintf("To %s, the account owner must confirm their identity, which a service-account token cannot do. Do it in the NodeRings console: %s\n\nAPI error: %v",
			what, portalDomainLink(name), err)
	}
	return err.Error()
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if framework.GoneIfNoID(ctx, req, resp) {
		return
	}
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetRegisteredDomain(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		// Not registered yet: keep it while its order is still open.
		if id := state.OrderID.ValueString(); id != "" {
			o, oerr := r.client.GetDomainOrder(ctx, id)
			if oerr == nil && !o.Final() {
				return
			}
		}
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading domain", err.Error())
		return
	}
	if state.Name.IsNull() {
		state.Name = types.StringValue(d.Name)
	}
	if state.Years.IsNull() {
		state.Years = types.Int64Value(1)
	}
	if state.MitConsent.IsNull() {
		state.MitConsent = types.BoolValue(d.AutoRenew)
	}
	setDomain(ctx, &state, d, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := state.ID.ValueString()
	var d *client.RegisteredDomain
	fail := func(summary string, err error, what string) {
		if what != "" {
			resp.Diagnostics.AddError(summary, reauthHint(err, name, what))
		} else {
			resp.Diagnostics.AddError(summary, err.Error())
		}
	}

	if !plan.RegistrantContactID.Equal(state.RegistrantContactID) {
		nd, pending, err := r.client.UpdateDomainRegistrant(ctx, name, plan.RegistrantContactID.ValueString())
		if err != nil {
			fail("Error changing the registrant", err, "change the registrant")
			return
		}
		if pending {
			resp.Diagnostics.AddWarning("Registrant change waits for approval",
				"The change of registrant was emailed for approval. registrant_contact_id shows the new contact once it is approved.")
		}
		d = nd
	}
	nsChanged := !plan.UseNodeRingsDNS.Equal(state.UseNodeRingsDNS) || (!plan.UseNodeRingsDNS.ValueBool() && !plan.Nameservers.Equal(state.Nameservers))
	if nsChanged {
		mode, ns := nsModeNodeRings, []string(nil)
		if !plan.UseNodeRingsDNS.ValueBool() {
			mode = nsModeCustom
			resp.Diagnostics.Append(plan.Nameservers.ElementsAs(ctx, &ns, false)...)
		}
		nd, err := r.client.SetDomainNameservers(ctx, name, mode, ns)
		if err != nil {
			fail("Error setting nameservers", err, "")
			return
		}
		d = nd
	}
	if !plan.DNSSEC.IsUnknown() && !plan.DNSSEC.IsNull() && (!plan.DNSSEC.Equal(state.DNSSEC) || nsChanged) {
		want := plan.DNSSEC.ValueBool()
		current := d
		if current == nil || nsChanged {
			var err error
			if current, err = r.client.GetRegisteredDomain(ctx, name); err != nil {
				fail("Error reading domain", err, "")
				return
			}
		}
		if dnssecOn(current) != want {
			mode := dnssecOff
			if want {
				mode = dnssecManaged
			}
			nd, err := r.client.SetDomainDNSSEC(ctx, name, mode)
			if err != nil {
				fail("Error setting DNSSEC", err, "")
				return
			}
			d = nd
		}
	}
	if !plan.AutoRenew.Equal(state.AutoRenew) || !plan.PaymentMethodID.Equal(state.PaymentMethodID) || (!plan.MitConsent.Equal(state.MitConsent) && plan.AutoRenew.ValueBool()) {
		nd, err := r.client.SetDomainAutoRenew(ctx, name, plan.AutoRenew.ValueBool(), plan.PaymentMethodID.ValueString(), plan.MitConsent.ValueBool())
		if err != nil {
			if client.ErrorReason(err) == client.ReasonAutoRenewAlreadyCharged {
				resp.Diagnostics.AddError("Auto-renew cannot be turned off now",
					"This term's renewal has already been charged, so auto-renew stays on until the renewal completes. Try again after it.\n\nAPI error: "+err.Error())
				return
			}
			fail("Error setting auto-renew", err, "")
			return
		}
		d = nd
	}
	if !plan.TransferLock.Equal(state.TransferLock) {
		nd, err := r.client.SetDomainTransferLock(ctx, name, plan.TransferLock.ValueBool())
		if err != nil {
			fail("Error setting the transfer lock", err, "unlock the domain")
			return
		}
		d = nd
	}
	if !plan.Privacy.Equal(state.Privacy) {
		nd, orderID, err := r.client.SetDomainPrivacy(ctx, name, plan.Privacy.ValueBool(), newKey("tf-privacy"))
		if err != nil {
			fail("Error setting WHOIS privacy", err, "")
			return
		}
		if orderID != "" {
			card, err := r.card(ctx, plan.PaymentMethodID)
			if err != nil {
				resp.Diagnostics.AddError("No card to pay for WHOIS privacy", err.Error())
				return
			}
			final, err := payOrder(ctx, r.client, orderID, card, plan.AcceptTermsVersion.ValueString(), false)
			if err != nil {
				resp.Diagnostics.AddError("Error paying for WHOIS privacy", err.Error())
				return
			}
			if msg := orderFailure(final); msg != "" {
				resp.Diagnostics.AddError("WHOIS privacy purchase failed", msg)
				return
			}
			nd = nil
		}
		d = nd
	}

	if d == nil {
		var err error
		if d, err = r.client.GetRegisteredDomain(ctx, name); err != nil {
			resp.Diagnostics.AddError("Error reading domain", err.Error())
			return
		}
	}
	plan.OrderID = state.OrderID
	setDomain(ctx, &plan, d, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete turns auto-renew off and forgets the domain. It stays registered
// until it expires.
func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := state.ID.ValueString()
	_, err := r.client.SetDomainAutoRenew(ctx, name, false, "", false)
	switch {
	case err == nil, client.IsNotFound(err):
	case client.IsFailedPrecondition(err):
		resp.Diagnostics.AddWarning("Auto-renew could not be turned off",
			fmt.Sprintf("%s was removed from the Terraform state, but auto-renew is still on: %v\nTurn it off in the console: %s", name, err, portalDomainLink(name)))
	default:
		resp.Diagnostics.AddError("Error turning auto-renew off", err.Error())
		return
	}
	tflogDomainForgotten(ctx, name)
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.ID), "."))
	if !domainNameRE.MatchString(name) {
		resp.Diagnostics.AddError("Invalid import ID", "Import a domain by its name, for example example.com.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

func dnssecOn(d *client.RegisteredDomain) bool {
	return d.DNSSEC != nil && d.DNSSEC.Mode != "" && d.DNSSEC.Mode != dnssecOff && d.DNSSEC.Mode != "DOMAIN_DNSSEC_MODE_UNSPECIFIED"
}

func normalizeNS(ns []string) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = strings.ToLower(strings.TrimSuffix(n, "."))
	}
	return out
}

func setDomain(ctx context.Context, m *domainModel, d *client.RegisteredDomain, diags *diag.Diagnostics) {
	m.ID = types.StringValue(d.Name)
	m.Name = types.StringValue(d.Name)
	m.TLD = types.StringValue(d.TLD)
	m.State = types.StringValue(framework.TrimEnum(d.State, "REGISTERED_DOMAIN_STATE_"))
	holds := make([]string, 0, len(d.Holds))
	for _, h := range d.Holds {
		holds = append(holds, framework.TrimEnum(h, "DOMAIN_HOLD_"))
	}
	m.Holds = framework.Strings(ctx, holds, diags)
	m.RegistrarName = types.StringValue(d.RegistrarName)
	m.RegisteredAt = framework.Time(d.RegisteredAt)
	m.ExpiresAt = framework.Time(d.ExpiresAt)
	m.RenewBy = framework.Time(d.RenewBy)
	m.AutoRenew = types.BoolValue(d.AutoRenew)
	m.TransferLock = types.BoolValue(d.TransferLock)
	m.Privacy = types.BoolValue(d.WhoisPrivacy)
	m.UseNodeRingsDNS = types.BoolValue(d.NsMode != nsModeCustom)
	// Keep the configured spelling when only case or a trailing dot differ.
	ns := normalizeNS(d.Nameservers)
	var prior []string
	if !m.Nameservers.IsNull() && !m.Nameservers.IsUnknown() {
		diags.Append(m.Nameservers.ElementsAs(ctx, &prior, false)...)
	}
	if prior == nil || !slices.Equal(normalizeNS(prior), ns) {
		m.Nameservers = framework.Strings(ctx, ns, diags)
	}
	if d.DNSZoneID != "" {
		m.DNSZoneID = types.StringValue(d.DNSZoneID)
	} else {
		m.DNSZoneID = types.StringNull()
	}
	m.DNSSEC = types.BoolValue(dnssecOn(d))
	status := "unsigned"
	if d.DNSSEC != nil && d.DNSSEC.Status != "" {
		status = framework.TrimEnum(d.DNSSEC.Status, "DOMAIN_DNSSEC_STATUS_")
	}
	m.DNSSECStatus = types.StringValue(status)
	if d.RegistrantContactID != "" {
		m.RegistrantContactID = types.StringValue(d.RegistrantContactID)
	}
}

func tflogDomainForgotten(ctx context.Context, name string) {
	tflog.Info(ctx, "Removed the domain from the state; it stays registered until it expires", map[string]any{"domain": name})
}
