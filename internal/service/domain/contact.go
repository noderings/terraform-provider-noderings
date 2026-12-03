package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/noderings/terraform-provider-noderings/internal/client"
	"github.com/noderings/terraform-provider-noderings/internal/framework"
)

var countryRE = regexp.MustCompile(`^[A-Z]{2}$`)

var (
	_ resource.Resource                = &contactResource{}
	_ resource.ResourceWithImportState = &contactResource{}
)

// NewContactResource returns the noderings_domain_contact resource.
func NewContactResource() resource.Resource { return &contactResource{} }

type contactResource struct{ client *client.Client }

type contactModel struct {
	ID             types.String `tfsdk:"id"`
	Kind           types.String `tfsdk:"kind"`
	Label          types.String `tfsdk:"label"`
	FirstName      types.String `tfsdk:"first_name"`
	LastName       types.String `tfsdk:"last_name"`
	Organization   types.String `tfsdk:"organization"`
	Email          types.String `tfsdk:"email"`
	Phone          types.String `tfsdk:"phone"`
	PhoneExt       types.String `tfsdk:"phone_ext"`
	Fax            types.String `tfsdk:"fax"`
	Street         types.String `tfsdk:"street"`
	Street2        types.String `tfsdk:"street2"`
	City           types.String `tfsdk:"city"`
	State          types.String `tfsdk:"state"`
	PostalCode     types.String `tfsdk:"postal_code"`
	Country        types.String `tfsdk:"country"`
	VATID          types.String `tfsdk:"vat_id"`
	ExtensionData  types.String `tfsdk:"extension_data"`
	TLDs           types.List   `tfsdk:"tlds"`
	IsDefault      types.Bool   `tfsdk:"is_default"`
	ConsentPublish types.Bool   `tfsdk:"consent_publish"`
	EmailVerified  types.Bool   `tfsdk:"email_verified"`
	DomainCount    types.Int64  `tfsdk:"domain_count"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func (r *contactResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_contact"
}

func (r *contactResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	opt := func(desc string, v ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, MarkdownDescription: desc, Validators: v}
	}
	req := func(desc string, v ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{Required: true, MarkdownDescription: desc, Validators: v}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A registrant contact for domain registrations (the owner details sent to the registry). " +
			"Use ASCII only; the API checks the fields for every TLD in `tlds`. Changing the name, organization or email of a " +
			"contact that owns live domains starts a change of registrant, which the owner must approve by email.\n\n" +
			"Destroying a contact that still owns registered domains (for example after destroying `noderings_domain`, which only " +
			"forgets the domain) keeps the contact in NodeRings and removes it from the Terraform state only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "Contact ID.", PlanModifiers: keep},
			"kind": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("individual"),
				MarkdownDescription: "`individual` or `organization`. Defaults to `individual`.",
				Validators:          []validator.String{stringvalidator.OneOf("individual", "organization")},
			},
			"label":          opt("Name for the address book.", stringvalidator.LengthAtMost(100)),
			"first_name":     req("First name.", stringvalidator.LengthBetween(1, 100)),
			"last_name":      req("Last name.", stringvalidator.LengthBetween(1, 100)),
			"organization":   opt("Organization name (required when `kind` is `organization`).", stringvalidator.LengthAtMost(255)),
			"email":          req("Email address. The registrant must verify it.", stringvalidator.LengthBetween(3, 254)),
			"phone":          req("Phone number in E.164 format, for example `+31201234567`. The API stores this form.", stringvalidator.LengthBetween(3, 32)),
			"phone_ext":      opt("Phone extension.", stringvalidator.LengthAtMost(16)),
			"fax":            opt("Fax number in E.164 format.", stringvalidator.LengthAtMost(32)),
			"street":         req("Street and number.", stringvalidator.LengthBetween(1, 255)),
			"street2":        opt("Second address line.", stringvalidator.LengthAtMost(255)),
			"city":           req("City.", stringvalidator.LengthBetween(1, 100)),
			"state":          opt("State or province (required in some countries).", stringvalidator.LengthAtMost(100)),
			"postal_code":    opt("Postal code (required in most countries).", stringvalidator.LengthAtMost(32)),
			"country":        req("Country, ISO 3166-1 alpha-2 in upper case, for example `NL`.", stringvalidator.RegexMatches(countryRE, "must be a two-letter upper-case country code")),
			"vat_id":         opt("VAT ID of an organization.", stringvalidator.LengthAtMost(32)),
			"extension_data": opt("TLD-specific fields as JSON keyed by TLD, for example `jsonencode({ us = { nexus_category = \"C11\" } })`."),
			"tlds": schema.ListAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "Also validate the contact for these TLDs (without the dot), for example the TLDs you register with it.",
			},
			"is_default": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Make this the organization's default registrant contact. Defaults to `false`.",
			},
			"consent_publish": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Consent to publishing the contact in WHOIS/RDAP where the registry allows hiding it. Defaults to `false`.",
			},
			"email_verified": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the email address was verified."},
			"domain_count":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Live domains using this contact. A contact in use cannot be deleted."},
			"created_at":     schema.StringAttribute{Computed: true, MarkdownDescription: "Creation time (RFC 3339).", PlanModifiers: keep},
		},
	}
}

func (r *contactResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFromResource(req, resp)
}

func contactInput(ctx context.Context, m *contactModel, diags *diag.Diagnostics) (client.DomainContactInput, []string) {
	in := client.DomainContactInput{
		Kind: "DOMAIN_CONTACT_KIND_" + strings.ToUpper(m.Kind.ValueString()), Label: m.Label.ValueString(),
		FirstName: m.FirstName.ValueString(), LastName: m.LastName.ValueString(), Organization: m.Organization.ValueString(),
		Email: m.Email.ValueString(), Phone: m.Phone.ValueString(), PhoneExt: m.PhoneExt.ValueString(), Fax: m.Fax.ValueString(),
		Street: m.Street.ValueString(), Street2: m.Street2.ValueString(), City: m.City.ValueString(), State: m.State.ValueString(),
		PostalCode: m.PostalCode.ValueString(), Country: m.Country.ValueString(), VATID: m.VATID.ValueString(),
		IsDefault: m.IsDefault.ValueBool(), ConsentPublish: m.ConsentPublish.ValueBool(),
	}
	if ext := m.ExtensionData.ValueString(); ext != "" {
		if !json.Valid([]byte(ext)) {
			diags.AddAttributeError(path.Root("extension_data"), "Invalid JSON", "extension_data must be a JSON object, for example jsonencode({ us = { nexus_category = \"C11\" } }).")
		}
		in.ExtensionData = json.RawMessage(ext)
	}
	var tlds []string
	if !m.TLDs.IsNull() && !m.TLDs.IsUnknown() {
		diags.Append(m.TLDs.ElementsAs(ctx, &tlds, false)...)
	}
	return in, tlds
}

func optString(prior types.String, v string) types.String {
	if v == "" && prior.IsNull() {
		return types.StringNull()
	}
	return types.StringValue(v)
}

func setContact(m *contactModel, c *client.DomainContact) {
	m.ID = types.StringValue(c.ID)
	m.Kind = types.StringValue(framework.TrimEnum(c.Kind, "DOMAIN_CONTACT_KIND_"))
	m.Label = optString(m.Label, c.Label)
	m.FirstName = types.StringValue(c.FirstName)
	m.LastName = types.StringValue(c.LastName)
	m.Organization = optString(m.Organization, c.Organization)
	m.Email = types.StringValue(c.Email)
	m.Phone = types.StringValue(c.Phone)
	m.PhoneExt = optString(m.PhoneExt, c.PhoneExt)
	m.Fax = optString(m.Fax, c.Fax)
	m.Street = types.StringValue(c.Street)
	m.Street2 = optString(m.Street2, c.Street2)
	m.City = types.StringValue(c.City)
	m.State = optString(m.State, c.State)
	m.PostalCode = optString(m.PostalCode, c.PostalCode)
	m.Country = types.StringValue(c.Country)
	m.VATID = optString(m.VATID, c.VATID)
	// Keep the configured JSON text when it means the same as the API's.
	if len(c.ExtensionData) == 0 || string(c.ExtensionData) == "null" || string(c.ExtensionData) == "{}" {
		if !m.ExtensionData.IsNull() && m.ExtensionData.ValueString() != "{}" {
			m.ExtensionData = types.StringNull()
		}
	} else if !jsonEqual(m.ExtensionData.ValueString(), c.ExtensionData) {
		m.ExtensionData = types.StringValue(string(c.ExtensionData))
	}
	m.IsDefault = types.BoolValue(c.IsDefault)
	m.ConsentPublish = types.BoolValue(c.ConsentPublish)
	m.EmailVerified = types.BoolValue(c.EmailVerified)
	m.DomainCount = types.Int64Value(int64(c.DomainCount))
	m.CreatedAt = framework.Time(c.Timestamps.CreateTime)
}

func jsonEqual(a string, b []byte) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}

func (r *contactResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, tlds := contactInput(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.client.CreateDomainContact(ctx, in, tlds)
	if err != nil {
		resp.Diagnostics.AddError("Error creating domain contact", err.Error())
		return
	}
	setContact(&plan, c)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *contactResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if framework.GoneIfNoID(ctx, req, resp) {
		return
	}
	var state contactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.client.GetDomainContact(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading domain contact", err.Error())
		return
	}
	setContact(&state, c)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *contactResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state contactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, tlds := contactInput(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	res, err := r.client.UpdateDomainContact(ctx, state.ID.ValueString(), in, tlds)
	if err != nil {
		resp.Diagnostics.AddError("Error updating domain contact", err.Error())
		return
	}
	if res.RegistrantChangeRequired {
		resp.Diagnostics.AddWarning("Change of registrant started",
			"The name, organization or email changed on the registrant of "+strings.Join(res.AffectedDomains, ", ")+
				". The registry records the new owner only after the approval email is confirmed; until then those domains keep the old details.")
	}
	plan.ID = state.ID
	setContact(&plan, res.Contact)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *contactResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteDomainContact(ctx, state.ID.ValueString())
	if err == nil || client.IsNotFound(err) {
		return
	}
	if client.IsFailedPrecondition(err) {
		// Destroying noderings_domain only forgets the domain, so its
		// registrant usually still owns it: forget the contact too.
		if c, gerr := r.client.GetDomainContact(ctx, state.ID.ValueString()); gerr == nil && c.DomainCount > 0 {
			resp.Diagnostics.AddWarning("Domain contact kept",
				fmt.Sprintf("Contact %s still owns %d registered domain(s), so NodeRings keeps it. It was removed from the Terraform state only.", state.ID.ValueString(), c.DomainCount))
			return
		}
	}
	resp.Diagnostics.AddError("Error deleting domain contact", err.Error())
}

func (r *contactResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
