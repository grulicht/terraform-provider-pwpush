package internal

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The data sources. Lists are list(object) attributes: protocol 5, which the
// provider serves, has no nested attributes.

// dataSource implements a data source from a schema and a read function.
type dataSource[T any] struct {
	name        string
	description string
	attributes  map[string]schema.Attribute
	// feature, when set, is the instance feature requireFeature checks.
	feature string
	// token marks a data source that needs an API token.
	token  bool
	read   func(ctx context.Context, c *APIClient, m *T, diags *diag.Diagnostics)
	client *APIClient
}

var _ datasource.DataSourceWithConfigure = (*dataSource[struct{}])(nil)

func (d *dataSource[T]) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *dataSource[T]) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: d.description, Attributes: d.attributes}
}

func (d *dataSource[T]) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (d *dataSource[T]) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m T
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	typeName := "pwpush_" + d.name
	if d.token && !requireToken(d.client, typeName, &resp.Diagnostics) {
		return
	}
	if d.feature != "" && !requireFeature(ctx, d.client, typeName, d.feature, &resp.Diagnostics) {
		return
	}
	d.read(ctx, d.client, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func computedDS(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func objectList(description string, attrTypes map[string]attr.Type) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, Description: description, ElementType: types.ObjectType{AttrTypes: attrTypes}}
}

func listOf[T any](ctx context.Context, attrTypes map[string]attr.Type, items []T, diags *diag.Diagnostics) types.List {
	if items == nil {
		items = []T{}
	}
	l, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: attrTypes}, items)
	diags.Append(d...)
	return l
}

// --- pwpush_version ------------------------------------------------------------

type versionModel struct {
	ApplicationVersion types.String `tfsdk:"application_version"`
	APIVersion         types.String `tfsdk:"api_version"`
	Edition            types.String `tfsdk:"edition"`
	Pro                types.Bool   `tfsdk:"pro"`
	AnonymousAccess    types.Bool   `tfsdk:"anonymous_access"`
	RequestsEnabled    types.Bool   `tfsdk:"requests_enabled"`
	WorkspacesEnabled  types.Bool   `tfsdk:"workspaces_enabled"`
	FilePushes         types.Bool   `tfsdk:"file_pushes_enabled"`
	URLPushes          types.Bool   `tfsdk:"url_pushes_enabled"`
	QRPushes           types.Bool   `tfsdk:"qr_pushes_enabled"`
	Features           types.String `tfsdk:"features"`
}

func newVersionDataSource() datasource.DataSource {
	return &dataSource[versionModel]{
		name: "version",
		description: "Version, edition and enabled features of the Password Pusher instance (GET /api/v2/version), e.g. to check " +
			"that file pushes or requests are available before using them.",
		attributes: map[string]schema.Attribute{
			"application_version": computedDS("Version of Password Pusher, e.g. \"2.20.1\"."),
			"api_version":         computedDS("Version of the API, e.g. \"2.0\"."),
			"edition":             computedDS("Edition: \"oss\" (open source) or the commercial edition of pwpush.com and Password Pusher Pro."),
			"pro":                 schema.BoolAttribute{Computed: true, Description: "Whether the instance is commercial (pwpush.com or Pro)."},
			"anonymous_access":    schema.BoolAttribute{Computed: true, Description: "Whether pushes can be created without an API token."},
			"requests_enabled":    schema.BoolAttribute{Computed: true, Description: "Whether requests (pwpush_request) are available."},
			"workspaces_enabled":  schema.BoolAttribute{Computed: true, Description: "Whether workspaces (pwpush_workspaces) are available."},
			"file_pushes_enabled": schema.BoolAttribute{Computed: true, Description: "Whether file pushes are enabled."},
			"url_pushes_enabled":  schema.BoolAttribute{Computed: true, Description: "Whether URL pushes are enabled."},
			"qr_pushes_enabled":   schema.BoolAttribute{Computed: true, Description: "Whether QR code pushes are enabled."},
			"features":            computedDS("The features object of the answer as JSON (use jsondecode())."),
		},
		read: func(ctx context.Context, c *APIClient, m *versionModel, diags *diag.Diagnostics) {
			var raw struct {
				Features json.RawMessage `json:"features"`
			}
			data, _, err := doRequest(ctx, c, http.MethodGet, "/version", nil, "", nil, nil)
			if err == nil {
				err = json.Unmarshal(data, &raw)
			}
			v, verr := c.Version(ctx)
			if err != nil || verr != nil {
				if err == nil {
					err = verr
				}
				diags.AddError("Unable to read the version", err.Error())
				return
			}
			m.ApplicationVersion = types.StringValue(v.ApplicationVersion)
			m.APIVersion = types.StringValue(v.APIVersion)
			m.Edition = types.StringValue(v.Edition)
			m.Pro = types.BoolValue(v.pro())
			m.AnonymousAccess = types.BoolValue(v.Features.AnonymousAccess)
			m.RequestsEnabled = types.BoolValue(v.Features.Requests.Enabled)
			m.WorkspacesEnabled = types.BoolValue(v.Features.Accounts.Enabled)
			m.FilePushes = types.BoolValue(v.Features.Pushes.FileAttachments.Enabled)
			m.URLPushes = types.BoolValue(v.Features.Pushes.URLPushes.Enabled)
			m.QRPushes = types.BoolValue(v.Features.Pushes.QRCodePushes.Enabled)
			features := "{}"
			if len(raw.Features) > 0 {
				if s, err := normalizeJSON(string(raw.Features)); err == nil {
					features = s
				}
			}
			m.Features = types.StringValue(features)
		},
	}
}

// --- pwpush_pushes -------------------------------------------------------------

var pushItemTypes = map[string]attr.Type{
	"url_token":             types.StringType,
	"name":                  types.StringType,
	"note":                  types.StringType,
	"html_url":              types.StringType,
	"json_url":              types.StringType,
	"expired":               types.BoolType,
	"expired_on":            types.StringType,
	"expires_at":            types.StringType,
	"expire_after_days":     types.Int64Type,
	"expire_after_duration": types.Int64Type,
	"expire_after_views":    types.Int64Type,
	"views_remaining":       types.Int64Type,
	"days_remaining":        types.Int64Type,
	"deletable_by_viewer":   types.BoolType,
	"retrieval_step":        types.BoolType,
	"workspace_id":          types.StringType,
	"created_at":            types.StringType,
}

type pushItem struct {
	URLToken            types.String `tfsdk:"url_token"`
	Name                types.String `tfsdk:"name"`
	Note                types.String `tfsdk:"note"`
	HTMLURL             types.String `tfsdk:"html_url"`
	JSONURL             types.String `tfsdk:"json_url"`
	Expired             types.Bool   `tfsdk:"expired"`
	ExpiredOn           types.String `tfsdk:"expired_on"`
	ExpiresAt           types.String `tfsdk:"expires_at"`
	ExpireAfterDays     types.Int64  `tfsdk:"expire_after_days"`
	ExpireAfterDuration types.Int64  `tfsdk:"expire_after_duration"`
	ExpireAfterViews    types.Int64  `tfsdk:"expire_after_views"`
	ViewsRemaining      types.Int64  `tfsdk:"views_remaining"`
	DaysRemaining       types.Int64  `tfsdk:"days_remaining"`
	DeletableByViewer   types.Bool   `tfsdk:"deletable_by_viewer"`
	RetrievalStep       types.Bool   `tfsdk:"retrieval_step"`
	WorkspaceID         types.String `tfsdk:"workspace_id"`
	CreatedAt           types.String `tfsdk:"created_at"`
}

func pushItemOf(p apiPush) pushItem {
	return pushItem{
		URLToken: types.StringValue(p.URLToken), Name: types.StringPointerValue(p.Name), Note: types.StringPointerValue(p.Note),
		HTMLURL: types.StringValue(p.HTMLURL), JSONURL: types.StringValue(p.JSONURL),
		Expired: types.BoolValue(p.Expired || p.Deleted), ExpiredOn: types.StringPointerValue(p.ExpiredOn),
		ExpiresAt: types.StringPointerValue(p.ExpiresAt), ExpireAfterDays: types.Int64PointerValue(p.ExpireAfterDays),
		ExpireAfterDuration: types.Int64PointerValue(p.ExpireAfterDuration), ExpireAfterViews: types.Int64PointerValue(p.ExpireAfterViews),
		ViewsRemaining: types.Int64PointerValue(p.ViewsRemaining), DaysRemaining: types.Int64PointerValue(p.DaysRemaining),
		DeletableByViewer: types.BoolPointerValue(p.DeletableByViewer), RetrievalStep: types.BoolPointerValue(p.RetrievalStep),
		WorkspaceID: stringOrNull(string(p.AccountID)), CreatedAt: types.StringValue(p.CreatedAt),
	}
}

type pushesModel struct {
	Status types.String `tfsdk:"status"`
	Pushes types.List   `tfsdk:"pushes"`
}

func newPushesDataSource() datasource.DataSource {
	return &dataSource[pushesModel]{
		name:  "pushes",
		token: true,
		description: "Lists the pushes of the token's user (GET /api/v2/pushes/active or /expired), without their payloads. " +
			"Needs an API token.",
		attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "\"active\" (the default) or \"expired\".",
				Validators:  []validator.String{stringvalidator.OneOf("active", "expired")},
			},
			"pushes": objectList("The pushes, newest first.", pushItemTypes),
		},
		read: func(ctx context.Context, c *APIClient, m *pushesModel, diags *diag.Diagnostics) {
			status := m.Status.ValueString()
			if status == "" {
				status = "active"
			}
			items, err := listPages[apiPush](ctx, c, "/pushes/"+status, nil)
			if err != nil {
				diags.AddError("Unable to list the pushes", err.Error())
				return
			}
			out := make([]pushItem, 0, len(items))
			for _, p := range items {
				out = append(out, pushItemOf(p))
			}
			m.Status = types.StringValue(status)
			m.Pushes = listOf(ctx, pushItemTypes, out, diags)
		},
	}
}

// --- previews and audit logs ---------------------------------------------------

type previewModel struct {
	URLToken types.String `tfsdk:"url_token"`
	URL      types.String `tfsdk:"url"`
}

func newPreviewDataSource(kind string) func() datasource.DataSource {
	feature := ""
	if kind == "request" {
		feature = "requests"
	}
	return func() datasource.DataSource {
		return &dataSource[previewModel]{
			name:    kind + "_preview",
			feature: feature,
			description: "Returns the secret URL of a " + kind + " (GET /api/v2/" + collections[kind] + "/:url_token/preview) without " +
				"retrieving it, so it uses up no view.",
			attributes: map[string]schema.Attribute{
				"url_token": schema.StringAttribute{Required: true, Description: "URL token of the " + kind + "."},
				"url":       computedDS("The fully qualified secret URL."),
			},
			read: func(ctx context.Context, c *APIClient, m *previewModel, diags *diag.Diagnostics) {
				p := collectionPath(kind, m.URLToken.ValueString(), "preview")
				u, err := previewURL(ctx, c, p)
				if err != nil {
					diags.AddError("Unable to preview the "+kind, err.Error())
					return
				}
				m.URL = types.StringValue(u)
			},
		}
	}
}

var auditLogTypes = map[string]attr.Type{
	"kind":       types.StringType,
	"ip":         types.StringType,
	"user_agent": types.StringType,
	"referrer":   types.StringType,
	"created_at": types.StringType,
}

type auditLogItem struct {
	Kind      types.String `tfsdk:"kind"`
	IP        types.String `tfsdk:"ip"`
	UserAgent types.String `tfsdk:"user_agent"`
	Referrer  types.String `tfsdk:"referrer"`
	CreatedAt types.String `tfsdk:"created_at"`
}

type auditModel struct {
	URLToken types.String `tfsdk:"url_token"`
	Logs     types.List   `tfsdk:"logs"`
}

func newAuditDataSource(kind string) func() datasource.DataSource {
	feature := ""
	kinds := "creation, view, expire, failed_passphrase, failed_view"
	if kind == "request" {
		feature = "requests"
		kinds = "creation, view, response, close, failed_passphrase, failed_view"
	}
	return func() datasource.DataSource {
		return &dataSource[auditModel]{
			name:    kind + "_audit",
			token:   true,
			feature: feature,
			description: "Returns the audit log of a " + kind + " of the token's user (GET /api/v2/" + collections[kind] + "/:url_token/audit): " +
				"who created, viewed or expired it, from where. Needs an API token.",
			attributes: map[string]schema.Attribute{
				"url_token": schema.StringAttribute{Required: true, Description: "URL token of the " + kind + "."},
				"logs":      objectList("The audit log entries, oldest first. kind is one of "+kinds+".", auditLogTypes),
			},
			read: func(ctx context.Context, c *APIClient, m *auditModel, diags *diag.Diagnostics) {
				logs, err := auditLogs(ctx, c, collectionPath(kind, m.URLToken.ValueString(), "audit"))
				if err != nil {
					diags.AddError("Unable to read the audit log", err.Error())
					return
				}
				out := make([]auditLogItem, 0, len(logs))
				for _, l := range logs {
					out = append(out, auditLogItem{
						Kind: types.StringValue(l.Kind), IP: types.StringValue(l.IP), UserAgent: types.StringValue(l.UserAgent),
						Referrer: types.StringPointerValue(l.Referrer), CreatedAt: types.StringValue(l.CreatedAt),
					})
				}
				m.Logs = listOf(ctx, auditLogTypes, out, diags)
			},
		}
	}
}

// --- pwpush_requests -----------------------------------------------------------

var requestItemTypes = map[string]attr.Type{
	"url_token":            types.StringType,
	"name":                 types.StringType,
	"note":                 types.StringType,
	"state":                types.StringType,
	"html_url":             types.StringType,
	"json_url":             types.StringType,
	"close_after_duration": types.Int64Type,
	"close_after_at":       types.StringType,
	"days_remaining":       types.Int64Type,
	"workspace_id":         types.StringType,
	"created_at":           types.StringType,
}

type requestItem struct {
	URLToken           types.String `tfsdk:"url_token"`
	Name               types.String `tfsdk:"name"`
	Note               types.String `tfsdk:"note"`
	State              types.String `tfsdk:"state"`
	HTMLURL            types.String `tfsdk:"html_url"`
	JSONURL            types.String `tfsdk:"json_url"`
	CloseAfterDuration types.Int64  `tfsdk:"close_after_duration"`
	CloseAfterAt       types.String `tfsdk:"close_after_at"`
	DaysRemaining      types.Int64  `tfsdk:"days_remaining"`
	WorkspaceID        types.String `tfsdk:"workspace_id"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

type requestsModel struct {
	Status   types.String `tfsdk:"status"`
	Requests types.List   `tfsdk:"requests"`
}

func newRequestsDataSource() datasource.DataSource {
	return &dataSource[requestsModel]{
		name:    "requests",
		token:   true,
		feature: "requests",
		description: "Lists the requests of the token's user (GET /api/v2/requests/active, /open, /ready or /closed), without " +
			"their content. Commercial instances; needs an API token.",
		attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "\"active\" (open and ready, the default), \"open\" (waiting for the answer), \"ready\" (answered) or \"closed\".",
				Validators:  []validator.String{stringvalidator.OneOf("active", "open", "ready", "closed")},
			},
			"requests": objectList("The requests.", requestItemTypes),
		},
		read: func(ctx context.Context, c *APIClient, m *requestsModel, diags *diag.Diagnostics) {
			status := m.Status.ValueString()
			if status == "" {
				status = "active"
			}
			items, err := listPages[apiRequest](ctx, c, "/requests/"+status, nil)
			if err != nil {
				diags.AddError("Unable to list the requests", err.Error())
				return
			}
			out := make([]requestItem, 0, len(items))
			for _, r := range items {
				out = append(out, requestItem{
					URLToken: types.StringValue(r.URLToken), Name: types.StringPointerValue(r.Name), Note: types.StringPointerValue(r.Note),
					State: types.StringValue(r.State), HTMLURL: types.StringValue(r.HTMLURL), JSONURL: types.StringValue(r.JSONURL),
					CloseAfterDuration: types.Int64PointerValue(r.CloseAfterDuration), CloseAfterAt: types.StringPointerValue(r.CloseAfterAt),
					DaysRemaining: types.Int64PointerValue(r.DaysRemaining), WorkspaceID: stringOrNull(string(r.AccountID)),
					CreatedAt: types.StringValue(r.CreatedAt),
				})
			}
			m.Status = types.StringValue(status)
			m.Requests = listOf(ctx, requestItemTypes, out, diags)
		},
	}
}

// --- pwpush_workspaces ---------------------------------------------------------

var workspaceTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"created_at": types.StringType,
	"updated_at": types.StringType,
}

type workspaceItem struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

type workspacesModel struct {
	Workspaces types.List `tfsdk:"workspaces"`
}

func newWorkspacesDataSource() datasource.DataSource {
	return &dataSource[workspacesModel]{
		name:    "workspaces",
		token:   true,
		feature: "workspaces",
		description: "Lists the workspaces the token's user belongs to (GET /api/v2/workspaces); pass an id as workspace_id of a " +
			"push or request. Commercial instances; needs an API token.",
		attributes: map[string]schema.Attribute{
			"workspaces": objectList("The workspaces.", workspaceTypes),
		},
		read: func(ctx context.Context, c *APIClient, m *workspacesModel, diags *diag.Diagnostics) {
			var items []apiWorkspace
			if err := doJSON(ctx, c, http.MethodGet, "/workspaces", nil, nil, &items); err != nil {
				diags.AddError("Unable to list the workspaces", err.Error())
				return
			}
			out := make([]workspaceItem, 0, len(items))
			for _, w := range items {
				out = append(out, workspaceItem{
					ID: types.StringValue(string(w.ID)), Name: types.StringValue(w.Name),
					CreatedAt: types.StringValue(w.CreatedAt), UpdatedAt: types.StringValue(w.UpdatedAt),
				})
			}
			m.Workspaces = listOf(ctx, workspaceTypes, out, diags)
		},
	}
}

var collections = map[string]string{"push": "pushes", "request": "requests"}

func collectionPath(kind, token, suffix string) string {
	if kind == "push" {
		return pushPath(token, suffix)
	}
	return requestPath(token, suffix)
}
