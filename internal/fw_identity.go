package internal

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Resource identity (Terraform 1.12+) and list resources (terraform query,
// Terraform 1.14+) of pushes and requests. The identity is the id attribute
// (the URL token, the import ID).
//
// withIdentity wraps a resource: it declares the identity, records it after
// Create, Read and Update, and imports by ID or by identity. State written by
// v0.x gets its identity on the next refresh, without a plan change.

type identityResource struct {
	resource.Resource
}

var (
	_ resource.ResourceWithIdentity    = (*identityResource)(nil)
	_ resource.ResourceWithConfigure   = (*identityResource)(nil)
	_ resource.ResourceWithImportState = (*identityResource)(nil)

	_ resource.ResourceWithConfigValidators = (*identityResource)(nil)
)

func withIdentity(newResource func() resource.Resource) func() resource.Resource {
	return func() resource.Resource { return &identityResource{Resource: newResource()} }
}

func (r *identityResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "URL token of the push or request: the resource's id attribute and import ID.",
			},
		},
	}
}

func (r *identityResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := r.Resource.(resource.ResourceWithConfigure); ok {
		c.Configure(ctx, req, resp)
	}
}

// ConfigValidators passes on the wrapped resource's validators.
func (r *identityResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	if v, ok := r.Resource.(resource.ResourceWithConfigValidators); ok {
		return v.ConfigValidators(ctx)
	}
	return nil
}

func (r *identityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.Resource.Create(ctx, req, resp)
	setIDIdentity(ctx, resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *identityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.Resource.Read(ctx, req, resp)
	setIDIdentity(ctx, resp.State, resp.Identity, &resp.Diagnostics)
}

func (r *identityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.Resource.Update(ctx, req, resp)
	setIDIdentity(ctx, resp.State, resp.Identity, &resp.Diagnostics)
}

// ImportState takes the ID from the import ID or from the identity and
// imports with the wrapped resource.
func (r *identityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" && req.Identity != nil {
		var id types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &id)...)
		if resp.Diagnostics.HasError() {
			return
		}
		req.ID = id.ValueString()
	}
	if req.ID == "" {
		resp.Diagnostics.AddError("Missing import ID", "Import with an ID or with an identity that sets id.")
		return
	}
	r.Resource.(resource.ResourceWithImportState).ImportState(ctx, req, resp)
	if resp.Identity != nil && !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), req.ID)...)
	}
}

func setIDIdentity(ctx context.Context, st tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics) {
	if identity == nil || st.Raw.IsNull() || diags.HasError() {
		return
	}
	var id types.String
	diags.Append(st.GetAttribute(ctx, path.Root("id"), &id)...)
	if id.IsNull() || id.IsUnknown() || id.ValueString() == "" {
		return
	}
	diags.Append(identity.SetAttribute(ctx, path.Root("id"), id)...)
}

// --- list resources ----------------------------------------------------------

type listItem struct {
	id, name string
}

type idListResource struct {
	name        string
	description string
	newResource func() resource.Resource
	filters     map[string]listschema.Attribute
	items       func(ctx context.Context, c *APIClient, config tfsdk.Config, diags *diag.Diagnostics) []listItem
	client      *APIClient
}

var (
	_ list.ListResource              = (*idListResource)(nil)
	_ list.ListResourceWithConfigure = (*idListResource)(nil)
)

func (r *idListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.name
}

func (r *idListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{Description: r.description, Attributes: r.filters}
}

func (r *idListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (r *idListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var diags diag.Diagnostics
	if r.client == nil {
		diags.AddError("Provider not configured", "The list resource needs a configured pwpush provider.")
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	items := r.items(ctx, r.client, req.Config, &diags)
	if diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	var res resource.Resource
	if req.IncludeResource {
		res = r.newResource()
		if c, ok := res.(resource.ResourceWithConfigure); ok {
			var cresp resource.ConfigureResponse
			c.Configure(ctx, resource.ConfigureRequest{ProviderData: r.client}, &cresp)
			if cresp.Diagnostics.HasError() {
				stream.Results = list.ListResultsStreamDiagnostics(cresp.Diagnostics)
				return
			}
		}
	}
	stream.Results = func(push func(list.ListResult) bool) {
		for _, item := range items {
			result := req.NewListResult(ctx)
			result.DisplayName = item.name
			result.Diagnostics.Append(result.Identity.SetAttribute(ctx, path.Root("id"), item.id)...)
			if res != nil && !result.Diagnostics.HasError() && !readListItem(ctx, res, item, &result) {
				continue // gone between the listing and the read
			}
			if !push(result) {
				return
			}
		}
	}
}

// readListItem fills the resource of a list result by importing and reading
// the object, as terraform import would.
func readListItem(ctx context.Context, res resource.Resource, item listItem, result *list.ListResult) bool {
	st := tfsdk.State{Schema: result.Resource.Schema, Raw: result.Resource.Raw}
	importResp := resource.ImportStateResponse{State: st, Identity: result.Identity}
	res.(resource.ResourceWithImportState).ImportState(ctx, resource.ImportStateRequest{ID: item.id}, &importResp)
	result.Diagnostics.Append(importResp.Diagnostics...)
	if result.Diagnostics.HasError() {
		return true
	}
	readResp := resource.ReadResponse{State: importResp.State, Identity: result.Identity}
	res.Read(ctx, resource.ReadRequest{State: importResp.State, Identity: result.Identity}, &readResp)
	result.Diagnostics.Append(readResp.Diagnostics...)
	if result.Diagnostics.HasError() {
		return true
	}
	if readResp.State.Raw.IsNull() {
		return false
	}
	result.Resource.Raw = readResp.State.Raw
	return true
}

var frameworkListResources = []func() list.ListResource{
	func() list.ListResource {
		return &idListResource{
			name: "push",
			description: "Lists the active pushes of the token's user (GET /api/v2/pushes/active), e.g. to import the ones Terraform " +
				"does not manage yet. Imported pushes have no payload in the state. Needs an API token.",
			newResource: withIdentity(newPushResource),
			filters:     map[string]listschema.Attribute{},
			items: func(ctx context.Context, c *APIClient, _ tfsdk.Config, diags *diag.Diagnostics) []listItem {
				if !requireToken(c, "pwpush_push", diags) {
					return nil
				}
				pushes, err := listPages[apiPush](ctx, c, "/pushes/active", nil)
				if err != nil {
					diags.AddError("Unable to list the pushes", err.Error())
					return nil
				}
				out := make([]listItem, 0, len(pushes))
				for _, p := range pushes {
					out = append(out, listItem{id: p.URLToken, name: displayName(p.Name, p.URLToken)})
				}
				return out
			},
		}
	},
	func() list.ListResource {
		return &idListResource{
			name: "request",
			description: "Lists the open and ready requests of the token's user (GET /api/v2/requests/active, commercial " +
				"instances), e.g. to import the ones Terraform does not manage yet. Needs an API token.",
			newResource: withIdentity(newRequestResource),
			filters:     map[string]listschema.Attribute{},
			items: func(ctx context.Context, c *APIClient, _ tfsdk.Config, diags *diag.Diagnostics) []listItem {
				if !requireToken(c, "pwpush_request", diags) || !requireFeature(ctx, c, "pwpush_request", "requests", diags) {
					return nil
				}
				requests, err := listPages[apiRequest](ctx, c, "/requests/active", nil)
				if err != nil {
					diags.AddError("Unable to list the requests", err.Error())
					return nil
				}
				out := make([]listItem, 0, len(requests))
				for _, r := range requests {
					out = append(out, listItem{id: r.URLToken, name: displayName(r.Name, r.URLToken)})
				}
				return out
			},
		}
	},
}

func displayName(name *string, token string) string {
	if name != nil && *name != "" {
		return *name + " (" + token + ")"
	}
	return token
}
