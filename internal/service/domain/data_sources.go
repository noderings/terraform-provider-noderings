package domain

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/noderings/terraform-provider-noderings/internal/client"
	"github.com/noderings/terraform-provider-noderings/internal/framework"
)

// --- noderings_domain ---

// NewDomainDataSource returns the noderings_domain data source.
func NewDomainDataSource() datasource.DataSource { return &domainDataSource{} }

type domainDataSource struct{ client *client.Client }

type domainDataModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	TLD                   types.String `tfsdk:"tld"`
	State                 types.String `tfsdk:"state"`
	Holds                 types.List   `tfsdk:"holds"`
	RegistrarName         types.String `tfsdk:"registrar_name"`
	RegisteredAt          types.String `tfsdk:"registered_at"`
	ExpiresAt             types.String `tfsdk:"expires_at"`
	RenewBy               types.String `tfsdk:"renew_by"`
	AutoRenew             types.Bool   `tfsdk:"auto_renew"`
	TransferLock          types.Bool   `tfsdk:"transfer_lock"`
	Privacy               types.Bool   `tfsdk:"privacy"`
	UseNodeRingsDNS       types.Bool   `tfsdk:"use_noderings_dns"`
	Nameservers           types.List   `tfsdk:"nameservers"`
	DNSZoneID             types.String `tfsdk:"dns_zone_id"`
	DNSSEC                types.Bool   `tfsdk:"dnssec"`
	DNSSECStatus          types.String `tfsdk:"dnssec_status"`
	RegistrantContactID   types.String `tfsdk:"registrant_contact_id"`
	RegistrantDisplayName types.String `tfsdk:"registrant_display_name"`
}

func (d *domainDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (d *domainDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	c := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	b := func(desc string) dsschema.BoolAttribute {
		return dsschema.BoolAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "Looks up a domain name the organization has registered through NodeRings.",
		Attributes: map[string]dsschema.Attribute{
			"name": dsschema.StringAttribute{
				Required: true, MarkdownDescription: "Domain name, for example `example.com`.",
				Validators: []validator.String{stringvalidator.RegexMatches(domainNameRE, "must be a lower-case domain name such as example.com")},
			},
			"id":                      c("Registered domain ID."),
			"tld":                     c("Top-level domain."),
			"state":                   c("Lifecycle state, for example `active` or `expired`."),
			"holds":                   dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Holds that block changes."},
			"registrar_name":          c("Sponsoring registrar."),
			"registered_at":           c("Registration time (RFC 3339)."),
			"expires_at":              c("Expiry time at the registry (RFC 3339)."),
			"renew_by":                c("Time the domain stops working if not renewed (RFC 3339)."),
			"auto_renew":              b("Whether the domain renews automatically."),
			"transfer_lock":           b("Whether the registrar transfer lock is on."),
			"privacy":                 b("Whether WHOIS privacy is on."),
			"use_noderings_dns":       b("Whether the domain uses NodeRings DNS."),
			"nameservers":             dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Nameservers at the registry."},
			"dns_zone_id":             c("NodeRings DNS zone of the domain, if any."),
			"dnssec":                  b("Whether DNSSEC is on."),
			"dnssec_status":           c("DNSSEC status."),
			"registrant_contact_id":   c("Registrant contact ID."),
			"registrant_display_name": c("Registrant name (company, else first and last name)."),
		},
	}
}

func (d *domainDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFromDataSource(req, resp)
}

func (d *domainDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg domainDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	dom, err := d.client.GetRegisteredDomain(ctx, cfg.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading domain", err.Error())
		return
	}
	var m domainModel
	m.Nameservers = types.ListNull(types.StringType)
	setDomain(ctx, &m, dom, &resp.Diagnostics)
	out := domainDataModel{
		ID: types.StringValue(dom.ID), Name: m.Name, TLD: m.TLD, State: m.State, Holds: m.Holds, RegistrarName: m.RegistrarName,
		RegisteredAt: m.RegisteredAt, ExpiresAt: m.ExpiresAt, RenewBy: m.RenewBy, AutoRenew: m.AutoRenew, TransferLock: m.TransferLock,
		Privacy: m.Privacy, UseNodeRingsDNS: m.UseNodeRingsDNS, Nameservers: m.Nameservers, DNSZoneID: m.DNSZoneID, DNSSEC: m.DNSSEC,
		DNSSECStatus: m.DNSSECStatus, RegistrantContactID: types.StringValue(dom.RegistrantContactID),
		RegistrantDisplayName: types.StringValue(dom.RegistrantDisplayName),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, out)...)
}

// --- noderings_domain_availability ---

// NewAvailabilityDataSource returns the noderings_domain_availability data source.
func NewAvailabilityDataSource() datasource.DataSource { return &availabilityDataSource{} }

type availabilityDataSource struct{ client *client.Client }

var availabilityAttrTypes = map[string]attr.Type{
	"name": types.StringType, "tld": types.StringType, "availability": types.StringType, "available": types.BoolType,
	"reason": types.StringType, "currency": types.StringType, "first_year_price": types.StringType, "renewal_price": types.StringType,
	"transfer_price": types.StringType, "privacy_price": types.StringType, "privacy_allowed": types.BoolType,
	"dnssec_allowed": types.BoolType, "min_years": types.Int64Type, "max_years": types.Int64Type, "owned_by_caller": types.BoolType,
}

func (d *availabilityDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_availability"
}

func (d *availabilityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	s := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	b := func(desc string) dsschema.BoolAttribute {
		return dsschema.BoolAttribute{Computed: true, MarkdownDescription: desc}
	}
	i := func(desc string) dsschema.Int64Attribute {
		return dsschema.Int64Attribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "Checks live whether domain names can be registered, with their prices (USD, before tax).",
		Attributes: map[string]dsschema.Attribute{
			"names": dsschema.ListAttribute{
				Required: true, ElementType: types.StringType, MarkdownDescription: "Domain names to check (1-25), for example `[\"example.com\"]`.",
				Validators: []validator.List{listvalidator.SizeBetween(1, 25)},
			},
			"available_names": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The names that can be registered now."},
			"results": dsschema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "One result per name, in the order asked.",
				NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
					"name":             s("Domain name."),
					"tld":              s("Top-level domain."),
					"availability":     s("`available`, `taken`, `premium`, `unsupported`, `reserved`, `invalid`, `blocked` or `unknown`."),
					"available":        b("Whether the name can be registered now."),
					"reason":           s("Why it cannot be registered."),
					"currency":         s("Currency of the prices."),
					"first_year_price": s("First-year registration price."),
					"renewal_price":    s("Price of each renewal year."),
					"transfer_price":   s("Transfer-in price."),
					"privacy_price":    s("WHOIS privacy add-on per year."),
					"privacy_allowed":  b("Whether WHOIS privacy is offered."),
					"dnssec_allowed":   b("Whether the TLD supports DNSSEC."),
					"min_years":        i("Shortest registration term."),
					"max_years":        i("Longest registration term."),
					"owned_by_caller":  b("Whether the organization already holds the name."),
				}},
			},
		},
	}
}

func (d *availabilityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFromDataSource(req, resp)
}

func (d *availabilityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var names []string
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("names"), &names)...)
	if resp.Diagnostics.HasError() {
		return
	}
	results, err := d.client.CheckDomains(ctx, names)
	if err != nil {
		resp.Diagnostics.AddError("Error checking domain availability", err.Error())
		return
	}
	items := make([]attr.Value, 0, len(results))
	available := []string{}
	for _, x := range results {
		ok := x.Availability == "DOMAIN_AVAILABILITY_AVAILABLE"
		if ok {
			available = append(available, x.Name)
		}
		obj, diags := types.ObjectValue(availabilityAttrTypes, map[string]attr.Value{
			"name": types.StringValue(x.Name), "tld": types.StringValue(x.TLD),
			"availability": types.StringValue(framework.TrimEnum(x.Availability, "DOMAIN_AVAILABILITY_")), "available": types.BoolValue(ok),
			"reason": types.StringValue(x.Reason), "currency": types.StringValue(x.Currency),
			"first_year_price": types.StringValue(x.FirstYearPrice), "renewal_price": types.StringValue(x.RenewalPrice),
			"transfer_price": types.StringValue(x.TransferPrice), "privacy_price": types.StringValue(x.PrivacyPrice),
			"privacy_allowed": types.BoolValue(x.PrivacyAllowed), "dnssec_allowed": types.BoolValue(x.DNSSECAllowed),
			"min_years": types.Int64Value(int64(x.MinYears)), "max_years": types.Int64Value(int64(x.MaxYears)),
			"owned_by_caller": types.BoolValue(x.OwnedByCaller),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: availabilityAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("names"), names)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("results"), list)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("available_names"), available)...)
}

// --- noderings_tld_prices ---

// NewTLDPricesDataSource returns the noderings_tld_prices data source.
func NewTLDPricesDataSource() datasource.DataSource { return &tldPricesDataSource{} }

type tldPricesDataSource struct{ client *client.Client }

var tldCategories = []string{"generic", "country", "tech", "business", "creative", "community", "geographic", "lifestyle", "shopping", "other"}

var tldAttrTypes = map[string]attr.Type{
	"tld": types.StringType, "currency": types.StringType, "register_price": types.StringType, "renew_price": types.StringType,
	"transfer_price": types.StringType, "restore_price": types.StringType, "privacy_price": types.StringType,
	"is_promotion": types.BoolType, "featured": types.BoolType, "min_years": types.Int64Type, "max_years": types.Int64Type,
	"privacy_allowed": types.BoolType, "dnssec_allowed": types.BoolType, "transfer_supported": types.BoolType,
	"category": types.StringType, "eligibility": types.StringType,
}

func (d *tldPricesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tld_prices"
}

func (d *tldPricesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	s := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	b := func(desc string) dsschema.BoolAttribute {
		return dsschema.BoolAttribute{Computed: true, MarkdownDescription: desc}
	}
	i := func(desc string) dsschema.Int64Attribute {
		return dsschema.Int64Attribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "The public NodeRings domain price list: every TLD on sale with its registration, renewal, transfer, restore and WHOIS privacy prices (USD, before tax).",
		Attributes: map[string]dsschema.Attribute{
			"featured_only": dsschema.BoolAttribute{Optional: true, MarkdownDescription: "Only the featured TLDs."},
			"category": dsschema.StringAttribute{
				Optional: true, MarkdownDescription: "Only TLDs of this category: `" + strings.Join(tldCategories, "`, `") + "`.",
				Validators: []validator.String{stringvalidator.OneOf(tldCategories...)},
			},
			"tlds": dsschema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "TLDs on sale.",
				NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
					"tld":                s("TLD without the dot, for example `com`."),
					"currency":           s("Currency of the prices."),
					"register_price":     s("First-year registration price."),
					"renew_price":        s("Renewal price per year."),
					"transfer_price":     s("Transfer-in price."),
					"restore_price":      s("Price to restore the domain from redemption."),
					"privacy_price":      s("WHOIS privacy add-on per year."),
					"is_promotion":       b("Whether the registration price is a promotion."),
					"featured":           b("Whether the TLD is featured."),
					"min_years":          i("Shortest registration term."),
					"max_years":          i("Longest registration term."),
					"privacy_allowed":    b("Whether WHOIS privacy is offered."),
					"dnssec_allowed":     b("Whether the TLD supports DNSSEC."),
					"transfer_supported": b("Whether transfers in are supported."),
					"category":           s("Category, for example `tech`."),
					"eligibility":        s("`anyone` or `residents_only`."),
				}},
			},
		},
	}
}

func (d *tldPricesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFromDataSource(req, resp)
}

func (d *tldPricesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var featured types.Bool
	var category types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("featured_only"), &featured)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("category"), &category)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cat := ""
	if v := category.ValueString(); v != "" {
		cat = "TLD_CATEGORY_" + strings.ToUpper(v)
	}
	tlds, err := d.client.ListTLDPrices(ctx, featured.ValueBool(), cat)
	if err != nil {
		resp.Diagnostics.AddError("Error listing TLD prices", err.Error())
		return
	}
	items := make([]attr.Value, 0, len(tlds))
	for _, x := range tlds {
		obj, diags := types.ObjectValue(tldAttrTypes, map[string]attr.Value{
			"tld": types.StringValue(x.TLD), "currency": types.StringValue(x.Currency),
			"register_price": types.StringValue(x.RegisterPrice), "renew_price": types.StringValue(x.RenewPrice),
			"transfer_price": types.StringValue(x.TransferPrice), "restore_price": types.StringValue(x.RestorePrice),
			"privacy_price": types.StringValue(x.PrivacyPrice), "is_promotion": types.BoolValue(x.IsPromotion),
			"featured": types.BoolValue(x.Featured), "min_years": types.Int64Value(int64(x.MinYears)), "max_years": types.Int64Value(int64(x.MaxYears)),
			"privacy_allowed": types.BoolValue(x.PrivacyAllowed), "dnssec_allowed": types.BoolValue(x.DNSSECAllowed),
			"transfer_supported": types.BoolValue(x.TransferSupported),
			"category":           types.StringValue(framework.TrimEnum(x.Category, "TLD_CATEGORY_")),
			"eligibility":        types.StringValue(framework.TrimEnum(x.Eligibility, "TLD_ELIGIBILITY_")),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: tldAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("featured_only"), featured)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("category"), category)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tlds"), list)...)
}
