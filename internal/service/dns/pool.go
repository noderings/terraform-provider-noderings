package dns

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/noderings/terraform-provider-noderings/internal/client"
	"github.com/noderings/terraform-provider-noderings/internal/framework"
)

// poolSummary is shared by the resource and the data source descriptions.
const poolSummary = "DNS Failover steers visitors with DNS answers. It is not a proxy or a load balancer in the traffic path: " +
	"a resolver that already has an answer keeps it until the record's TTL runs out, so a failover, a drain or any other change " +
	"reaches most visitors within one to two minutes and is never instant. " +
	"DNS Failover is in early access and must be open to your organization."

var (
	poolTypes      = []string{"A", "AAAA", "CNAME"}
	poolModes      = []string{"failover", "weighted", "geo"}
	poolAllDown    = []string{"keep", "all", "fallback"}
	poolContinents = []string{"AF", "AN", "AS", "EU", "NA", "OC", "SA"}
)

var (
	_ resource.Resource                   = &poolResource{}
	_ resource.ResourceWithImportState    = &poolResource{}
	_ resource.ResourceWithValidateConfig = &poolResource{}
)

// NewPoolResource returns the noderings_dns_pool resource.
func NewPoolResource() resource.Resource { return &poolResource{} }

type poolResource struct{ client *client.Client }

type poolModel struct {
	ID               types.String `tfsdk:"id"`
	ZoneID           types.String `tfsdk:"zone_id"`
	Name             types.String `tfsdk:"name"`
	Type             types.String `tfsdk:"type"`
	TTL              types.Int64  `tfsdk:"ttl"`
	HoldSeconds      types.Int64  `tfsdk:"hold_seconds"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	Locked           types.Bool   `tfsdk:"locked"`
	Mode             types.String `tfsdk:"mode"`
	AllDown          types.String `tfsdk:"all_down"`
	Fallback         types.String `tfsdk:"fallback"`
	ForcedAddress    types.String `tfsdk:"forced_address"`
	ForcedEndpointID types.String `tfsdk:"forced_endpoint_id"`
	ChannelIDs       types.Set    `tfsdk:"channel_ids"`
	Endpoints        types.List   `tfsdk:"endpoints"`
	DeleteRecord     types.Bool   `tfsdk:"delete_record"`
	FQDN             types.String `tfsdk:"fqdn"`
	Status           types.String `tfsdk:"status"`
	Published        types.List   `tfsdk:"published"`
}

type poolEndpointModel struct {
	ID        types.String `tfsdk:"id"`
	Address   types.String `tfsdk:"address"`
	Label     types.String `tfsdk:"label"`
	Priority  types.Int64  `tfsdk:"priority"`
	MonitorID types.String `tfsdk:"monitor_id"`
	Drained   types.Bool   `tfsdk:"drained"`
	Weight    types.Int64  `tfsdk:"weight"`
	Region    types.String `tfsdk:"region"`
}

var poolEndpointType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id": types.StringType, "address": types.StringType, "label": types.StringType, "priority": types.Int64Type,
	"monitor_id": types.StringType, "drained": types.BoolType, "weight": types.Int64Type, "region": types.StringType,
}}

func (r *poolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_pool"
}

func (r *poolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A DNS Failover pool: one health-checked `A`, `AAAA` or `CNAME` record in a zone hosted on NodeRings DNS. " +
			"The pool owns the record and answers with its healthy endpoints: the best priority (`failover`), one chosen by weight (`weighted`) " +
			"or the ones for the visitor's continent (`geo`). An uptime monitor decides each endpoint's health.\n\n" +
			poolSummary + "\n\n" +
			"Do not manage the same name and type with `noderings_dns_record` or `noderings_dns_geo_record` as well: the pool writes that record.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, MarkdownDescription: "Pool ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"zone_id": schema.StringAttribute{Required: true, MarkdownDescription: "Zone ID.", PlanModifiers: replace, Validators: []validator.String{framework.UUID()}},
			"name": schema.StringAttribute{
				Required: true, PlanModifiers: replace,
				MarkdownDescription: "Owner name relative to the zone, in lower case, for example `app`. Use `@` for the apex.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 253), stringvalidator.RegexMatches(ownerNameRE, "must be a lower-case name relative to the zone, such as app or @")},
			},
			"type": schema.StringAttribute{
				Required: true, PlanModifiers: replace,
				MarkdownDescription: "Record type: `A`, `AAAA` or `CNAME`. A `CNAME` pool answers with one host name and supports only the `failover` mode.",
				Validators:          []validator.String{stringvalidator.OneOf(poolTypes...)},
			},
			"ttl": schema.Int64Attribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Time to live of the record in seconds, 30 to 300. Your plan sets the lowest value you may use. " +
					"When unset, the API uses 60 or your plan's minimum, whichever is higher. A lower TTL makes changes reach visitors sooner.",
				Validators:    []validator.Int64{int64validator.Between(30, 300)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"hold_seconds": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(300),
				MarkdownDescription: "How long an endpoint must be up again before it answers again, 0 to 86400 seconds. Defaults to `300`.",
				Validators:          []validator.Int64{int64validator.Between(0, 86400)},
			},
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Whether the pool updates its record. A disabled pool leaves the record as it is. Defaults to `true`.",
			},
			"locked": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Keep the record as it is now; health is still tracked. Defaults to `false`.",
			},
			"mode": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("failover"),
				MarkdownDescription: "How healthy endpoints answer: `failover` (the best priority), `weighted` (one endpoint chosen by `weight`) " +
					"or `geo` (the endpoints of the visitor's continent). Defaults to `failover`.",
				Validators: []validator.String{stringvalidator.OneOf(poolModes...)},
			},
			"all_down": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("keep"),
				MarkdownDescription: "The answer when no endpoint is healthy: `keep` (the last answer), `all` (every endpoint) or `fallback` (the `fallback` address). Defaults to `keep`.",
				Validators:          []validator.String{stringvalidator.OneOf(poolAllDown...)},
			},
			"fallback": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The address (or host name, for a `CNAME` pool) to answer with when no endpoint is healthy. Required when `all_down` is `fallback`, and not allowed otherwise.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"forced_address": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Answer with this one endpoint whatever its health, until the attribute is removed. Must be the `address` of one of `endpoints`. " +
					"Like every change, it reaches most visitors within one to two minutes.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"forced_endpoint_id": schema.StringAttribute{Computed: true, MarkdownDescription: "ID of the endpoint `forced_address` selects; empty when no endpoint is forced."},
			"channel_ids": schema.SetAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "IDs of the notification channels for failover alerts. Without any, the organization's owners get an e-mail.",
				Validators:          []validator.Set{setvalidator.ValueStringsAre(framework.UUID())},
			},
			"endpoints": schema.ListNestedAttribute{
				Required: true,
				MarkdownDescription: "The addresses the pool can answer with. An update replaces the whole list: an endpoint whose `address` is unchanged keeps its ID and health, " +
					"a new address is a new endpoint. Your plan sets how many endpoints a pool may have.",
				Validators: []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{Computed: true, MarkdownDescription: "Endpoint ID."},
					"address": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "A public IPv4 address (`A`), a public IPv6 address (`AAAA`) or a full host name (`CNAME`). Each address may appear once.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"label": schema.StringAttribute{
						Optional: true, Computed: true, Default: stringdefault.StaticString(""),
						MarkdownDescription: "A name for the endpoint, up to 64 characters.",
						Validators:          []validator.String{stringvalidator.LengthAtMost(64)},
					},
					"priority": schema.Int64Attribute{
						Optional: true, Computed: true, Default: int64default.StaticInt64(1),
						MarkdownDescription: "`1` answers first; a higher number is a backup. Endpoints that share a priority answer together. Defaults to `1`.",
						Validators:          []validator.Int64{int64validator.Between(1, 100)},
					},
					"monitor_id": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "ID of the uptime monitor that decides this endpoint's health (a ping, port, HTTP or game check). Without one the endpoint always counts as healthy.",
						Validators:          []validator.String{framework.UUID()},
					},
					"drained": schema.BoolAttribute{
						Optional: true, Computed: true, Default: booldefault.StaticBool(false),
						MarkdownDescription: "Take the endpoint out of the answer until this is set back to `false`, for example for maintenance. Defaults to `false`.",
					},
					"weight": schema.Int64Attribute{
						Optional: true, Computed: true, Default: int64default.StaticInt64(1),
						MarkdownDescription: "The endpoint's share of answers in a `weighted` pool and inside a region of a `geo` pool, 1 to 1000. Defaults to `1`.",
						Validators:          []validator.Int64{int64validator.Between(1, 1000)},
					},
					"region": schema.StringAttribute{
						Optional: true, Computed: true, Default: stringdefault.StaticString(""),
						MarkdownDescription: "`geo` mode only. The continent this endpoint serves: `AF`, `AN`, `AS`, `EU`, `NA`, `OC` or `SA`. " +
							"Empty (the default) serves every continent that has no endpoint of its own.",
						Validators: []validator.String{stringvalidator.OneOf(append([]string{""}, poolContinents...)...)},
					},
				}},
			},
			"delete_record": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "What destroying the pool does to its DNS record. `true` (the default) removes the record with the pool. " +
					"`false` leaves it in the zone as a normal record with the addresses it answers with at that moment.",
			},
			"fqdn": schema.StringAttribute{
				Computed: true, MarkdownDescription: "The full name of the record.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{Computed: true, MarkdownDescription: "`healthy`, `failover`, `all_down`, `forced`, `locked`, `frozen`, `disabled` or `pending`."},
			"published": schema.ListAttribute{
				Computed: true, ElementType: types.StringType,
				MarkdownDescription: "The addresses the record answers with now. Use the `noderings_dns_pool` data source for each endpoint's health.",
			},
		},
	}
}

func (r *poolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = framework.ClientFromResource(req, resp)
}

// canonAddress writes an endpoint address the way the API stores it: an IP
// address in canonical form, a host name in lower case without a final dot.
func canonAddress(v string) string {
	v = strings.TrimSpace(v)
	if a, err := netip.ParseAddr(v); err == nil {
		return a.Unmap().WithZone("").String()
	}
	return strings.TrimSuffix(strings.ToLower(v), ".")
}

// checkAddress reports why v cannot be an address of a pool of this type.
func checkAddress(rrtype, v string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(v))
	switch rrtype {
	case "CNAME":
		if err == nil {
			return v + " is an IP address. A CNAME pool needs host names; use an A or AAAA pool for addresses."
		}
		if !strings.Contains(canonAddress(v), ".") {
			return v + " is not a full host name."
		}
	case "A", "AAAA":
		if err != nil {
			return v + " is not an IP address."
		}
		a = a.Unmap()
		if rrtype == "A" && !a.Is4() {
			return "An A pool needs IPv4 addresses. " + v + " is IPv6."
		}
		if rrtype == "AAAA" && !a.Is6() {
			return "An AAAA pool needs IPv6 addresses. " + v + " is IPv4."
		}
		if !a.IsGlobalUnicast() || a.IsPrivate() {
			return v + " is not a public address."
		}
	}
	return ""
}

func known(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

func (r *poolResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m poolModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An unset mode or all_down takes its default; an unknown one is checked at apply by the API.
	mode, modeKnown := "failover", !m.Mode.IsUnknown()
	if known(m.Mode) {
		mode = m.Mode.ValueString()
	}
	rrtype := ""
	if known(m.Type) {
		rrtype = m.Type.ValueString()
	}
	if rrtype == "CNAME" && modeKnown && mode != "failover" {
		resp.Diagnostics.AddAttributeError(path.Root("mode"), "CNAME pools only fail over",
			"A CNAME pool answers with one host name, so its mode must be failover. Use an A or AAAA pool for weighted or geo answers.")
	}
	if !m.AllDown.IsUnknown() && !m.Fallback.IsUnknown() {
		wantsFallback := known(m.AllDown) && m.AllDown.ValueString() == "fallback"
		switch {
		case wantsFallback && m.Fallback.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root("fallback"), "Missing fallback", "Set fallback when all_down is \"fallback\".")
		case !wantsFallback && !m.Fallback.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root("fallback"), "Unused fallback", "fallback is only used when all_down is \"fallback\". Remove it or set all_down = \"fallback\".")
		case wantsFallback && rrtype != "":
			if msg := checkAddress(rrtype, m.Fallback.ValueString()); msg != "" {
				resp.Diagnostics.AddAttributeError(path.Root("fallback"), "Invalid fallback", msg)
			}
		}
	}
	if m.Endpoints.IsNull() || m.Endpoints.IsUnknown() {
		return
	}
	var eps []poolEndpointModel
	resp.Diagnostics.Append(m.Endpoints.ElementsAs(ctx, &eps, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	seen := map[string]bool{}
	allKnown := true
	for i, e := range eps {
		at := path.Root("endpoints").AtListIndex(i)
		if known(e.Region) && e.Region.ValueString() != "" && modeKnown && mode != "geo" {
			resp.Diagnostics.AddAttributeError(at.AtName("region"), "Region needs geo mode", "region is only used when mode is \"geo\". Remove it or set mode = \"geo\".")
		}
		if !known(e.Address) {
			allKnown = false
			continue
		}
		addr := e.Address.ValueString()
		if rrtype != "" {
			if msg := checkAddress(rrtype, addr); msg != "" {
				resp.Diagnostics.AddAttributeError(at.AtName("address"), "Invalid endpoint address", msg)
			}
		}
		if seen[canonAddress(addr)] {
			resp.Diagnostics.AddAttributeError(at.AtName("address"), "Duplicate endpoint address", "Address "+addr+" is listed twice.")
		}
		seen[canonAddress(addr)] = true
	}
	if known(m.ForcedAddress) && allKnown && !seen[canonAddress(m.ForcedAddress.ValueString())] {
		resp.Diagnostics.AddAttributeError(path.Root("forced_address"), "Unknown forced address", "forced_address must be the address of one of the pool's endpoints.")
	}
}

// poolSettings builds the writable settings from a plan. ids maps a canonical
// address to the ID of the endpoint that has it now.
func poolSettings(ctx context.Context, plan *poolModel, ids map[string]string, diags *diag.Diagnostics) client.DNSPoolSettings {
	var eps []poolEndpointModel
	diags.Append(plan.Endpoints.ElementsAs(ctx, &eps, false)...)
	out := client.DNSPoolSettings{
		HoldSeconds: int32(plan.HoldSeconds.ValueInt64()),
		Mode:        plan.Mode.ValueString(), AllDown: plan.AllDown.ValueString(), Fallback: plan.Fallback.ValueString(),
		ChannelIDs: []string{},
	}
	if known(plan.TTL) {
		out.TTL = client.Int64(plan.TTL.ValueInt64())
	}
	if known(plan.ChannelIDs) {
		diags.Append(plan.ChannelIDs.ElementsAs(ctx, &out.ChannelIDs, false)...)
	}
	for _, e := range eps {
		out.Endpoints = append(out.Endpoints, client.DNSPoolEndpoint{
			ID: ids[canonAddress(e.Address.ValueString())], Address: e.Address.ValueString(), Label: e.Label.ValueString(),
			Priority:  int32(e.Priority.ValueInt64()),
			MonitorID: e.MonitorID.ValueString(), Drained: e.Drained.ValueBool(),
			Weight: int32(e.Weight.ValueInt64()),
			Region: e.Region.ValueString(),
		})
	}
	return out
}

func endpointIDs(p *client.DNSPool) map[string]string {
	ids := map[string]string{}
	for _, e := range p.Endpoints {
		ids[canonAddress(e.Address)] = e.ID
	}
	return ids
}

// write sends the plan as a full update of pool id. ids maps a canonical
// address to the ID of the endpoint that has it now. The API only forces an
// endpoint that already exists, so forcing one that this update adds takes a
// second request.
func (r *poolResource) write(ctx context.Context, id string, plan *poolModel, ids map[string]string, diags *diag.Diagnostics) *client.DNSPool {
	set := poolSettings(ctx, plan, ids, diags)
	if diags.HasError() {
		return nil
	}
	up := client.DNSPoolUpdate{Enabled: plan.Enabled.ValueBool(), Locked: plan.Locked.ValueBool(), DNSPoolSettings: set}
	forced := ""
	if known(plan.ForcedAddress) {
		forced = canonAddress(plan.ForcedAddress.ValueString())
		up.ForcedEndpointID = ids[forced]
	}
	got, err := r.client.UpdateDNSPool(ctx, id, up)
	if err == nil && forced != "" && up.ForcedEndpointID == "" {
		now := endpointIDs(got)
		if up.ForcedEndpointID = now[forced]; up.ForcedEndpointID == "" {
			diags.AddAttributeError(path.Root("forced_address"), "Unknown forced address", "forced_address must be the address of one of the pool's endpoints.")
			return nil
		}
		for i := range up.Endpoints {
			up.Endpoints[i].ID = now[canonAddress(up.Endpoints[i].Address)]
		}
		got, err = r.client.UpdateDNSPool(ctx, id, up)
	}
	if err != nil {
		diags.AddError("Error updating DNS pool", poolError(err))
		return nil
	}
	return got
}

func (r *poolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan poolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	set := poolSettings(ctx, &plan, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.CreateDNSPool(ctx, client.DNSPoolCreate{
		ZoneID: plan.ZoneID.ValueString(), Name: plan.Name.ValueString(), Type: plan.Type.ValueString(), DNSPoolSettings: set,
	})
	if err != nil {
		msg := poolError(err)
		if client.IsAlreadyExists(err) {
			msg += "\n\nImport the existing pool with `terraform import <address> <pool_id>`."
		}
		resp.Diagnostics.AddError("Error creating DNS pool", msg)
		return
	}
	// A new pool is enabled, unlocked and not forced, and the API reads a hold
	// time of 0 as "use the default" on create. Anything else needs an update.
	if !plan.Enabled.ValueBool() || plan.Locked.ValueBool() || known(plan.ForcedAddress) || plan.HoldSeconds.ValueInt64() == 0 {
		if !known(plan.TTL) {
			plan.TTL = types.Int64Value(int64(got.TTL))
		}
		updated := r.write(ctx, got.ID, &plan, endpointIDs(got), &resp.Diagnostics)
		if updated == nil {
			// Do not leave a half-configured pool that Terraform does not track.
			if derr := r.client.DeleteDNSPool(ctx, got.ID, true); derr != nil && !client.IsNotFound(derr) {
				resp.Diagnostics.AddError("Error removing the new DNS pool",
					fmt.Sprintf("Pool %s was created but could not be configured or removed: %s. Delete it in the console or import it.", got.ID, derr))
			}
			return
		}
		got = updated
	}
	setPool(ctx, &plan, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *poolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if framework.GoneIfNoID(ctx, req, resp) {
		return
	}
	var state poolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.GetDNSPool(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading DNS pool", poolError(err))
		return
	}
	if state.DeleteRecord.IsNull() {
		state.DeleteRecord = types.BoolValue(true)
	}
	setPool(ctx, &state, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *poolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state poolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API matches endpoints by ID; Terraform matches them by address.
	ids := map[string]string{}
	var prior []poolEndpointModel
	resp.Diagnostics.Append(state.Endpoints.ElementsAs(ctx, &prior, false)...)
	for _, e := range prior {
		ids[canonAddress(e.Address.ValueString())] = e.ID.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	got := r.write(ctx, state.ID.ValueString(), &plan, ids, &resp.Diagnostics)
	if got == nil {
		return
	}
	setPool(ctx, &plan, got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *poolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state poolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteRecord := state.DeleteRecord.IsNull() || state.DeleteRecord.ValueBool()
	err := r.client.DeleteDNSPool(ctx, state.ID.ValueString(), deleteRecord)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting DNS pool", poolError(err))
	}
}

func (r *poolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// keep returns the configured spelling when it means the same as the API's value.
func keep(prior types.String, api string, same func(a, b string) bool) types.String {
	if known(prior) && same(prior.ValueString(), api) {
		return prior
	}
	return types.StringValue(api)
}

func sameAddress(a, b string) bool { return canonAddress(a) == canonAddress(b) }

// setPool writes the API's pool into the model. Endpoints keep the order of
// the model (the API sorts them by priority and address); endpoints the model
// does not have yet follow in the API's order.
func setPool(ctx context.Context, m *poolModel, p *client.DNSPool, diags *diag.Diagnostics) {
	var prior []poolEndpointModel
	if known(m.Endpoints) {
		diags.Append(m.Endpoints.ElementsAs(ctx, &prior, false)...)
	}
	byAddr := map[string]*client.DNSPoolEndpoint{}
	byID := map[string]*client.DNSPoolEndpoint{}
	for i := range p.Endpoints {
		byAddr[canonAddress(p.Endpoints[i].Address)] = &p.Endpoints[i]
		byID[p.Endpoints[i].ID] = &p.Endpoints[i]
	}
	used := map[string]bool{}
	eps := make([]poolEndpointModel, 0, len(p.Endpoints))
	add := func(e *client.DNSPoolEndpoint, old *poolEndpointModel) {
		used[e.ID] = true
		x := poolEndpointModel{
			ID: types.StringValue(e.ID), Address: types.StringValue(e.Address), Label: types.StringValue(e.Label),
			Priority: types.Int64Value(int64(e.Priority)), MonitorID: types.StringNull(), Drained: types.BoolValue(e.Drained),
			Weight: types.Int64Value(int64(e.Weight)), Region: types.StringValue(e.Region),
		}
		if e.MonitorID != "" {
			x.MonitorID = types.StringValue(e.MonitorID)
		}
		if old != nil {
			x.Address = keep(old.Address, e.Address, sameAddress)
			if e.MonitorID != "" {
				x.MonitorID = keep(old.MonitorID, e.MonitorID, strings.EqualFold)
			}
		}
		eps = append(eps, x)
	}
	for i := range prior {
		if e := byAddr[canonAddress(prior[i].Address.ValueString())]; e != nil && !used[e.ID] {
			add(e, &prior[i])
		}
	}
	for i := range p.Endpoints {
		if !used[p.Endpoints[i].ID] {
			add(&p.Endpoints[i], nil)
		}
	}
	list, d := types.ListValueFrom(ctx, poolEndpointType, eps)
	diags.Append(d...)
	m.Endpoints = list

	m.ID = types.StringValue(p.ID)
	m.ZoneID = keep(m.ZoneID, p.ZoneID, strings.EqualFold)
	m.Name = keep(m.Name, p.Name, strings.EqualFold)
	m.Type = types.StringValue(p.Type)
	m.TTL = types.Int64Value(int64(p.TTL))
	m.HoldSeconds = types.Int64Value(int64(p.HoldSeconds))
	m.Enabled = types.BoolValue(p.Enabled)
	m.Locked = types.BoolValue(p.Locked)
	m.Mode = types.StringValue(p.Mode)
	m.AllDown = types.StringValue(p.AllDown)
	if p.Fallback == "" {
		m.Fallback = types.StringNull()
	} else {
		m.Fallback = keep(m.Fallback, p.Fallback, sameAddress)
	}
	m.ForcedEndpointID = types.StringValue(p.ForcedEndpointID)
	if e := byID[p.ForcedEndpointID]; p.ForcedEndpointID != "" && e != nil {
		m.ForcedAddress = keep(m.ForcedAddress, e.Address, sameAddress)
	} else {
		m.ForcedAddress = types.StringNull()
	}
	if len(p.ChannelIDs) == 0 && !known(m.ChannelIDs) {
		m.ChannelIDs = types.SetNull(types.StringType)
	} else {
		ids := p.ChannelIDs
		if ids == nil {
			ids = []string{}
		}
		set, d := types.SetValueFrom(ctx, types.StringType, ids)
		diags.Append(d...)
		m.ChannelIDs = set
	}
	m.FQDN = types.StringValue(p.FQDN)
	m.Status = types.StringValue(p.Status)
	m.Published = framework.Strings(ctx, p.Published, diags)
}

// poolError explains the errors that need more than the API's message.
func poolError(err error) string {
	msg := err.Error()
	var e *client.Error
	if !errors.As(err, &e) {
		return msg
	}
	switch {
	case e.Code == client.CodePermissionDenied:
		msg += "\n\nDNS Failover is in early access. Ask NodeRings support to open it for your organization, and check that the token may manage DNS."
	case e.HTTPStatus == 503:
		msg += "\n\nThe DNS backend did not accept the change. Nothing was published; try again."
	}
	return msg
}

// --- noderings_dns_pool data source ---

// NewPoolDataSource returns the noderings_dns_pool data source.
func NewPoolDataSource() datasource.DataSource { return &poolDataSource{} }

type poolDataSource struct{ client *client.Client }

type poolDataModel struct {
	ID               types.String            `tfsdk:"id"`
	FQDN             types.String            `tfsdk:"fqdn"`
	Type             types.String            `tfsdk:"type"`
	ZoneID           types.String            `tfsdk:"zone_id"`
	ZoneName         types.String            `tfsdk:"zone_name"`
	Name             types.String            `tfsdk:"name"`
	TTL              types.Int64             `tfsdk:"ttl"`
	HoldSeconds      types.Int64             `tfsdk:"hold_seconds"`
	Enabled          types.Bool              `tfsdk:"enabled"`
	Locked           types.Bool              `tfsdk:"locked"`
	Mode             types.String            `tfsdk:"mode"`
	AllDown          types.String            `tfsdk:"all_down"`
	Fallback         types.String            `tfsdk:"fallback"`
	ForcedEndpointID types.String            `tfsdk:"forced_endpoint_id"`
	ChannelIDs       types.List              `tfsdk:"channel_ids"`
	Status           types.String            `tfsdk:"status"`
	LastError        types.String            `tfsdk:"last_error"`
	Published        types.List              `tfsdk:"published"`
	PublishedAt      types.String            `tfsdk:"published_at"`
	CreatedAt        types.String            `tfsdk:"created_at"`
	Endpoints        []poolEndpointDataModel `tfsdk:"endpoints"`
	Regions          []poolRegionDataModel   `tfsdk:"regions"`
}

type poolEndpointDataModel struct {
	ID            types.String `tfsdk:"id"`
	Address       types.String `tfsdk:"address"`
	Label         types.String `tfsdk:"label"`
	Priority      types.Int64  `tfsdk:"priority"`
	MonitorID     types.String `tfsdk:"monitor_id"`
	Drained       types.Bool   `tfsdk:"drained"`
	Weight        types.Int64  `tfsdk:"weight"`
	Region        types.String `tfsdk:"region"`
	Healthy       types.Bool   `tfsdk:"healthy"`
	HealthySince  types.String `tfsdk:"healthy_since"`
	Serving       types.Bool   `tfsdk:"serving"`
	MonitorName   types.String `tfsdk:"monitor_name"`
	MonitorState  types.String `tfsdk:"monitor_state"`
	MonitorKind   types.String `tfsdk:"monitor_kind"`
	MonitorTarget types.String `tfsdk:"monitor_target"`
}

type poolRegionDataModel struct {
	Region  types.String `tfsdk:"region"`
	Answers types.List   `tfsdk:"answers"`
	Source  types.String `tfsdk:"source"`
}

func (d *poolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_pool"
}

func (d *poolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "Looks up a DNS Failover pool by ID or by the full name of its record, with its live state: " +
			"what the record answers with now and each endpoint's health.\n\n" + poolSummary,
		Attributes: map[string]dsschema.Attribute{
			"id":   dsschema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Pool ID."},
			"fqdn": dsschema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Full name of the pool's record, for example `app.example.com`."},
			"type": dsschema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Record type: `A`, `AAAA` or `CNAME`. Set it with `fqdn` when the name has both an `A` and an `AAAA` pool.",
				Validators:          []validator.String{stringvalidator.OneOf(poolTypes...)},
			},
			"zone_id":            str("Zone ID."),
			"zone_name":          str("Domain name of the zone."),
			"name":               str("Owner name relative to the zone; `@` for the apex."),
			"ttl":                dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Time to live of the record in seconds."},
			"hold_seconds":       dsschema.Int64Attribute{Computed: true, MarkdownDescription: "How long an endpoint must be up again before it answers again."},
			"enabled":            dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the pool updates its record."},
			"locked":             dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the record is kept as it is; health is still tracked."},
			"mode":               str("`failover`, `weighted` or `geo`."),
			"all_down":           str("The answer when no endpoint is healthy: `keep`, `all` or `fallback`."),
			"fallback":           str("The fallback address; empty unless `all_down` is `fallback`."),
			"forced_endpoint_id": str("ID of the endpoint that answers whatever its health; empty when none is forced."),
			"channel_ids":        dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Notification channels for failover alerts."},
			"status":             str("`healthy`, `failover`, `all_down`, `forced`, `locked`, `frozen`, `disabled` or `pending`."),
			"last_error":         str("Why the last change could not be published; empty when it was."),
			"published":          dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The addresses the record answers with now."},
			"published_at":       str("When the record last changed (RFC 3339)."),
			"created_at":         str("Creation time (RFC 3339)."),
			"endpoints": dsschema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The pool's endpoints, by priority and address.",
				NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
					"id":             str("Endpoint ID."),
					"address":        str("Address or host name."),
					"label":          str("Name of the endpoint."),
					"priority":       dsschema.Int64Attribute{Computed: true, MarkdownDescription: "`1` answers first; a higher number is a backup."},
					"monitor_id":     str("Uptime monitor that decides health; empty means always healthy."),
					"drained":        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the endpoint is taken out of the answer."},
					"weight":         dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Share of answers in a `weighted` or `geo` pool."},
					"region":         str("Continent the endpoint serves in a `geo` pool; empty serves the rest."),
					"healthy":        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the endpoint counts as healthy."},
					"healthy_since":  str("Since when the endpoint has been healthy (RFC 3339)."),
					"serving":        dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the record holds this address now."},
					"monitor_name":   str("Name of the monitor."),
					"monitor_state":  str("`unknown`, `up`, `down`, `degraded`, `paused` or `missing`; empty without a monitor."),
					"monitor_kind":   str("Kind of check."),
					"monitor_target": str("What the monitor checks."),
				}},
			},
			"regions": dsschema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "What each continent gets from a `geo` pool now; empty for other modes.",
				NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
					"region":  str("Continent code, or `default` for every other visitor."),
					"answers": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Addresses answered there."},
					"source":  str("The region whose endpoints answer: the region itself, the nearest one with a healthy endpoint, or `default`."),
				}},
			},
		},
	}
}

func (d *poolDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("fqdn"))}
}

func (d *poolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = framework.ClientFromDataSource(req, resp)
}

func (d *poolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg poolDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var p *client.DNSPool
	if id := cfg.ID.ValueString(); id != "" {
		got, err := d.client.GetDNSPool(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Error reading DNS pool", poolError(err))
			return
		}
		p = got
	} else {
		list, err := d.client.ListDNSPools(ctx, "")
		if err != nil {
			resp.Diagnostics.AddError("Error listing DNS pools", poolError(err))
			return
		}
		if !list.Available {
			resp.Diagnostics.AddError("DNS Failover is not available",
				"DNS Failover is in early access and is not open to this organization yet. Ask NodeRings support to open it.")
			return
		}
		want := canonAddress(cfg.FQDN.ValueString())
		var found []*client.DNSPool
		for i := range list.Pools {
			if canonAddress(list.Pools[i].FQDN) == want && (cfg.Type.IsNull() || list.Pools[i].Type == cfg.Type.ValueString()) {
				found = append(found, &list.Pools[i])
			}
		}
		switch len(found) {
		case 0:
			resp.Diagnostics.AddError("DNS pool not found", "The organization has no DNS Failover pool for "+want+".")
			return
		case 1:
			p = found[0]
		default:
			resp.Diagnostics.AddError("More than one DNS pool", want+" has more than one pool. Set type to A or AAAA to choose one.")
			return
		}
	}
	out := poolDataModel{
		ID: types.StringValue(p.ID), FQDN: types.StringValue(p.FQDN), Type: types.StringValue(p.Type),
		ZoneID: types.StringValue(p.ZoneID), ZoneName: types.StringValue(p.ZoneName), Name: types.StringValue(p.Name),
		TTL: types.Int64Value(int64(p.TTL)), HoldSeconds: types.Int64Value(int64(p.HoldSeconds)),
		Enabled: types.BoolValue(p.Enabled), Locked: types.BoolValue(p.Locked),
		Mode: types.StringValue(p.Mode), AllDown: types.StringValue(p.AllDown), Fallback: types.StringValue(p.Fallback),
		ForcedEndpointID: types.StringValue(p.ForcedEndpointID), ChannelIDs: framework.Strings(ctx, p.ChannelIDs, &resp.Diagnostics),
		Status: types.StringValue(p.Status), LastError: types.StringValue(p.LastError),
		Published: framework.Strings(ctx, p.Published, &resp.Diagnostics), PublishedAt: framework.Time(p.PublishedAt), CreatedAt: framework.Time(p.CreateTime),
		Endpoints: []poolEndpointDataModel{}, Regions: []poolRegionDataModel{},
	}
	for _, e := range p.Endpoints {
		out.Endpoints = append(out.Endpoints, poolEndpointDataModel{
			ID: types.StringValue(e.ID), Address: types.StringValue(e.Address), Label: types.StringValue(e.Label),
			Priority: types.Int64Value(int64(e.Priority)), MonitorID: types.StringValue(e.MonitorID), Drained: types.BoolValue(e.Drained),
			Weight: types.Int64Value(int64(e.Weight)), Region: types.StringValue(e.Region),
			Healthy: types.BoolValue(e.Healthy), HealthySince: framework.Time(e.HealthySince), Serving: types.BoolValue(e.Serving),
			MonitorName: types.StringValue(e.MonitorName), MonitorState: types.StringValue(e.MonitorState),
			MonitorKind: types.StringValue(e.MonitorKind), MonitorTarget: types.StringValue(e.MonitorTarget),
		})
	}
	for _, r := range p.Regions {
		out.Regions = append(out.Regions, poolRegionDataModel{
			Region: types.StringValue(r.Region), Answers: framework.Strings(ctx, r.Answers, &resp.Diagnostics), Source: types.StringValue(r.Source),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, out)...)
}
