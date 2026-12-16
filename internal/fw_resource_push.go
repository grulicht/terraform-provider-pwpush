package internal

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// pwpush_push: a push (POST /api/v2/pushes). A push cannot be changed, so
// every argument requires replacement. Destroying it expires it (DELETE).
// With an API token the provider refreshes it from the token user's active
// and expired pushes; a push that expired (views or time used up) stays in
// the state with expired = true, unless recreate_on_expiry asks for a new one.

var (
	_ resource.ResourceWithConfigure        = (*pushResource)(nil)
	_ resource.ResourceWithImportState      = (*pushResource)(nil)
	_ resource.ResourceWithConfigValidators = (*pushResource)(nil)
)

func newPushResource() resource.Resource { return &pushResource{} }

type pushResource struct{ client *APIClient }

type pushModel struct {
	ID                     types.String `tfsdk:"id"`
	Payload                types.String `tfsdk:"payload"`
	PayloadWO              types.String `tfsdk:"payload_wo"`
	PayloadWOVersion       types.Int64  `tfsdk:"payload_wo_version"`
	Kind                   types.String `tfsdk:"kind"`
	Note                   types.String `tfsdk:"note"`
	Name                   types.String `tfsdk:"name"`
	Passphrase             types.String `tfsdk:"passphrase"`
	ExpireAfterDays        types.Int64  `tfsdk:"expire_after_days"`
	ExpireAfterDuration    types.Int64  `tfsdk:"expire_after_duration"`
	ExpireAfterViews       types.Int64  `tfsdk:"expire_after_views"`
	DeletableByViewer      types.Bool   `tfsdk:"deletable_by_viewer"`
	RetrievalStep          types.Bool   `tfsdk:"retrieval_step"`
	AccountID              types.Int64  `tfsdk:"account_id"`
	WorkspaceID            types.String `tfsdk:"workspace_id"`
	Files                  types.List   `tfsdk:"files"`
	NotifyEmailsTo         types.String `tfsdk:"notify_emails_to"`
	NotifyEmailsToLocale   types.String `tfsdk:"notify_emails_to_locale"`
	NotifyRecipients       types.Bool   `tfsdk:"notify_recipients"`
	AuthenticatedRecipient types.Bool   `tfsdk:"authenticated_recipients"`
	RecreateOnExpiry       types.Bool   `tfsdk:"recreate_on_expiry"`
	URLToken               types.String `tfsdk:"url_token"`
	HTMLURL                types.String `tfsdk:"html_url"`
	JSONURL                types.String `tfsdk:"json_url"`
	Expired                types.Bool   `tfsdk:"expired"`
	ExpiredOn              types.String `tfsdk:"expired_on"`
	ExpiresAt              types.String `tfsdk:"expires_at"`
	ViewsRemaining         types.Int64  `tfsdk:"views_remaining"`
	DaysRemaining          types.Int64  `tfsdk:"days_remaining"`
	CreatedAt              types.String `tfsdk:"created_at"`
}

// durationValues documents the expire_after_duration and close_after_duration enum.
const durationValues = "0 = 15 minutes, 1 = 30 minutes, 2 = 45 minutes, 3 = 1 hour, 4 = 6 hours, 5 = 12 hours, 6 = 1 day, " +
	"7 = 2 days, 8 = 3 days, 9 = 4 days, 10 = 5 days, 11 = 6 days, 12 = 1 week, 13 = 2 weeks, 14 = 3 weeks, 15 = 1 month, " +
	"16 = 2 months, 17 = 3 months"

func (r *pushResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_push"
}

// replacedInt64 is an optional argument the instance fills in when it is not
// configured (its default), which requires replacement when changed.
func replacedInt64(description string, validators ...validator.Int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		Optional: true, Computed: true, Description: description, Validators: validators,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown(), int64planmodifier.RequiresReplace()},
	}
}

func replacedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional: true, Computed: true, Description: description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown(), boolplanmodifier.RequiresReplace()},
	}
}

// replacedString is an optional string argument that requires replacement.
func replacedString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true, Description: description, Validators: validators,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

func stableInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Computed: true, Description: description,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func stableBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Computed: true, Description: description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// notifyAttributes are the e-mail arguments pushes and requests share
// (commercial instances only).
func notifyAttributes(what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"notify_emails_to": replacedString("Comma-separated e-mail addresses of the recipients: the Auto-Dispatch allowlist and/or " +
			"the Authenticated Recipients. It sends no e-mail by itself when notify_recipients is false. Commercial instances only."),
		"notify_emails_to_locale": replacedString("Language of the e-mails (e.g. \"en\", \"de\"). Defaults to the workspace's, then the " +
			"instance's default language. Commercial instances only."),
		"notify_recipients": schema.BoolAttribute{
			Optional: true, Description: "E-mail the secret link of the " + what + " to notify_emails_to when it is created (Auto-Dispatch). " +
				"Unset follows the workspace policy. Commercial instances only.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
		},
		"authenticated_recipients": schema.BoolAttribute{
			Optional: true, Description: "Require the recipients in notify_emails_to to verify their e-mail with a one-time code before " +
				"they see the " + what + " (browser only: retrieving it through the API is refused). Commercial instances only.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
		},
		"workspace_id": replacedString("Workspace to create the " + what + " in (e.g. \"acct_oxQdpMWVm\", see the pwpush_workspaces data " +
			"source). Defaults to your default workspace. Commercial instances only."),
	}
}

func (r *pushResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed: true, Description: "URL token of the push (the import ID).",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"payload": schema.StringAttribute{
			Optional: true, Sensitive: true,
			Description: "The secret to share: text, a URL (kind = \"url\") or the text of a QR code (kind = \"qr\"). It is stored in the " +
				"state; use payload_wo to keep it out. Exactly one of payload, payload_wo is required unless files are attached.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"payload_wo": schema.StringAttribute{
			Optional: true, WriteOnly: true,
			Description: "The secret to share, write-only (Terraform 1.11+): it is written neither to the plan nor to the state, for " +
				"example the result of the ephemeral pwpush_password. Change payload_wo_version to push a new value.",
		},
		"payload_wo_version": schema.Int64Attribute{
			Optional: true, Description: "Version of payload_wo; changing it creates a new push with the current payload_wo.",
			PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
		},
		"kind": func() schema.StringAttribute {
			a := optionalStringDefault("Kind of the push: \"text\", \"file\", \"url\" or \"qr\". Defaults to \"text\" (\"file\" when files are attached).", "text", true)
			a.Validators = []validator.String{stringvalidator.OneOf("text", "file", "url", "qr")}
			return a
		}(),
		"note": optionalString("Private note about the push, shown only to its creator (with an API token).", true),
		"name": optionalString("Name of the push, shown in the dashboard and e-mails.", true),
		"passphrase": func() schema.StringAttribute {
			a := optionalString("Passphrase the recipient has to enter to see the push.", true)
			a.Sensitive = true
			return a
		}(),
		"expire_after_days": replacedInt64("Days after which the push expires (1-90 on the open-source edition). Unset takes the "+
			"instance's default; commercial instances map it to the closest expire_after_duration.", int64validator.Between(1, 90)),
		"expire_after_duration": replacedInt64("Time after which the push expires, on commercial instances (the open-source edition "+
			"ignores it and uses expire_after_days): "+durationValues+". Unset takes the instance's default.", int64validator.Between(0, 17)),
		"expire_after_views": replacedInt64("Views after which the push expires (1-100). Unset takes the instance's default.",
			int64validator.Between(1, 100)),
		"deletable_by_viewer": replacedBool("Whether the recipient may expire the push. Unset takes the instance's default."),
		"retrieval_step": replacedBool("Whether the recipient has to click through an extra page before the secret is shown, which " +
			"keeps chat and e-mail link scanners from using up views. Unset takes the instance's default."),
		"account_id": func() schema.Int64Attribute {
			a := schema.Int64Attribute{
				Optional: true, Computed: true,
				Description:        "Numeric workspace ID. Use workspace_id.",
				DeprecationMessage: "Use workspace_id: workspace IDs are prefixed strings now (account_id is still sent when workspace_id is not set).",
				PlanModifiers:      []planmodifier.Int64{compatDefault{def: types.Int64Value(0)}, int64planmodifier.RequiresReplace()},
			}
			return a
		}(),
		"files": schema.ListAttribute{
			Optional: true, ElementType: types.StringType,
			Description: "Paths of local files to attach (kind \"file\"; needs an API token and file pushes enabled on the instance). " +
				"Changing the list or a path creates a new push; changing a file's content does not.",
			Validators:    []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			PlanModifiers: []planmodifier.List{compatEmptyList{}, listRequiresReplace()},
		},
		"recreate_on_expiry": schema.BoolAttribute{
			Optional: true, Computed: true,
			Description: "Create a new push when this one has expired (views or time used up, or expired by the recipient): the " +
				"refresh removes the expired push from the state. Needs an API token. Defaults to false: an expired push stays in " +
				"the state with expired = true.",
			PlanModifiers: []planmodifier.Bool{compatDefault{def: types.BoolValue(false)}},
		},
		"url_token":       stableString("URL token of the push (same as id)."),
		"html_url":        stableString("Secret URL to send to the recipient."),
		"json_url":        stableString("Secret URL of the JSON form of the push."),
		"expired":         stableBool("Whether the push has expired (refreshed with an API token)."),
		"expired_on":      stableString("When the push expired (RFC 3339); null while it is active."),
		"expires_at":      stableString("When the push expires (RFC 3339), on commercial instances; null once expired."),
		"views_remaining": stableInt64("Views left before the push expires (refreshed with an API token)."),
		"days_remaining":  stableInt64("Whole days left before the push expires (refreshed with an API token)."),
		"created_at":      stableString("When the push was created (RFC 3339)."),
	}
	for k, v := range notifyAttributes("push") {
		attrs[k] = v
	}
	resp.Schema = schema.Schema{
		Description: "Creates a push: a secret (text, URL, QR code or files) behind a secret URL that expires after a number of " +
			"views or a time. Destroying the push expires it. With an API token the provider refreshes its state (views " +
			"remaining, expired) and the push can be imported by its URL token.",
		Attributes: attrs,
	}
}

func (r *pushResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(path.MatchRoot("payload"), path.MatchRoot("payload_wo")),
		resourcevalidator.AtLeastOneOf(path.MatchRoot("payload"), path.MatchRoot("payload_wo"), path.MatchRoot("files")),
		resourcevalidator.Conflicting(path.MatchRoot("account_id"), path.MatchRoot("workspace_id")),
	}
}

func (r *pushResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (r *pushResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m pushModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload := m.Payload.ValueString()
	if wo := writeOnlyConfigString(ctx, req.Config, path.Root("payload_wo"), &resp.Diagnostics); wo != "" {
		payload = wo
	}
	files := stringList(ctx, m.Files, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	proOnlyWarnings(ctx, r.client, "pwpush_push", map[string]bool{
		"expire_after_duration":    !m.ExpireAfterDuration.IsUnknown() && !m.ExpireAfterDuration.IsNull(),
		"notify_emails_to":         m.NotifyEmailsTo.ValueString() != "",
		"notify_emails_to_locale":  m.NotifyEmailsToLocale.ValueString() != "",
		"notify_recipients":        !m.NotifyRecipients.IsNull(),
		"authenticated_recipients": !m.AuthenticatedRecipient.IsNull(),
		"workspace_id":             m.WorkspaceID.ValueString() != "",
	}, &resp.Diagnostics)

	fields := map[string]string{"payload": payload}
	kind := m.Kind.ValueString()
	if len(files) > 0 && kind == "text" {
		kind = "file"
	}
	setString(fields, "kind", kind)
	setString(fields, "name", m.Name.ValueString())
	setString(fields, "note", m.Note.ValueString())
	setString(fields, "passphrase", m.Passphrase.ValueString())
	setString(fields, "notify_emails_to", m.NotifyEmailsTo.ValueString())
	setString(fields, "notify_emails_to_locale", m.NotifyEmailsToLocale.ValueString())
	setInt64(fields, "expire_after_days", m.ExpireAfterDays)
	setInt64(fields, "expire_after_duration", m.ExpireAfterDuration)
	setInt64(fields, "expire_after_views", m.ExpireAfterViews)
	setBool(fields, "deletable_by_viewer", m.DeletableByViewer)
	setBool(fields, "retrieval_step", m.RetrievalStep)
	setBool(fields, "notify_recipients", m.NotifyRecipients)
	setBool(fields, "authenticated_recipients", m.AuthenticatedRecipient)
	workspace := m.WorkspaceID.ValueString()
	if workspace == "" && m.AccountID.ValueInt64() != 0 {
		workspace = strconv.FormatInt(m.AccountID.ValueInt64(), 10)
	}

	out, err := createObject[apiPush](ctx, r.client, "/pushes", "push", fields, workspace, files)
	r.client.pushes.reset()
	if err != nil {
		resp.Diagnostics.AddError("Unable to create the push", err.Error())
		return
	}
	m.ID = types.StringValue(out.URLToken)
	m.applyAPI(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// applyAPI copies the API's answer into the model. A configured argument
// keeps its configured value (the API may answer with a derived one); an
// unset one takes the instance's value.
func (m *pushModel) applyAPI(p *apiPush) {
	m.URLToken = types.StringValue(p.URLToken)
	m.HTMLURL = types.StringValue(p.HTMLURL)
	m.JSONURL = types.StringValue(p.JSONURL)
	m.Expired = types.BoolValue(p.Expired || p.Deleted)
	m.ExpiredOn = types.StringPointerValue(p.ExpiredOn)
	m.ExpiresAt = types.StringPointerValue(p.ExpiresAt)
	m.ViewsRemaining = types.Int64PointerValue(p.ViewsRemaining)
	m.DaysRemaining = types.Int64PointerValue(p.DaysRemaining)
	if p.CreatedAt != "" || m.CreatedAt.IsUnknown() {
		m.CreatedAt = types.StringValue(p.CreatedAt)
	}
	m.ExpireAfterDays = keepOrInt64(m.ExpireAfterDays, p.ExpireAfterDays)
	m.ExpireAfterDuration = keepOrInt64(m.ExpireAfterDuration, p.ExpireAfterDuration)
	m.ExpireAfterViews = keepOrInt64(m.ExpireAfterViews, p.ExpireAfterViews)
	m.DeletableByViewer = keepOrBool(m.DeletableByViewer, p.DeletableByViewer)
	m.RetrievalStep = keepOrBool(m.RetrievalStep, p.RetrievalStep)
	if m.AccountID.IsUnknown() {
		m.AccountID = types.Int64Value(0)
	}
	if m.RecreateOnExpiry.IsUnknown() || m.RecreateOnExpiry.IsNull() {
		m.RecreateOnExpiry = types.BoolValue(false)
	}
}

// keepOrInt64 keeps a known value (configured, or from the state) and takes
// the API's value for an unknown one.
func keepOrInt64(v types.Int64, api *int64) types.Int64 {
	if !v.IsUnknown() {
		return v
	}
	return types.Int64PointerValue(api)
}

func keepOrBool(v types.Bool, api *bool) types.Bool {
	if !v.IsUnknown() {
		return v
	}
	return types.BoolPointerValue(api)
}

func (r *pushResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m pushModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	imported := m.HTMLURL.IsNull()
	if r.client == nil || r.client.Token == "" {
		if imported {
			resp.Diagnostics.AddError("Import needs an API token", "pwpush_push is imported from your pushes; set the provider attribute token (or PWPUSH_TOKEN).")
		}
		return // without a token the push cannot be read: keep the state
	}
	p, ended, found, err := r.client.pushes.lookup(ctx, r.client, m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the pushes", err.Error())
		return
	}
	if !found {
		if imported {
			resp.Diagnostics.AddError("Push not found", fmt.Sprintf("No push with URL token %q among the active and expired pushes of the token's user.", m.ID.ValueString()))
			return
		}
		// Created anonymously or by another user (e.g. by v0.x without a
		// token): it cannot be read, so the state stays as it is.
		return
	}
	if (ended || p.Expired) && m.RecreateOnExpiry.ValueBool() {
		resp.State.RemoveResource(ctx)
		return
	}
	if imported {
		m.importFrom(&p)
	}
	m.URLToken = types.StringValue(p.URLToken)
	m.HTMLURL = types.StringValue(p.HTMLURL)
	m.JSONURL = types.StringValue(p.JSONURL)
	m.Expired = types.BoolValue(ended || p.Expired || p.Deleted)
	m.ExpiredOn = types.StringPointerValue(p.ExpiredOn)
	m.ExpiresAt = types.StringPointerValue(p.ExpiresAt)
	m.ViewsRemaining = types.Int64PointerValue(p.ViewsRemaining)
	m.DaysRemaining = types.Int64PointerValue(p.DaysRemaining)
	if p.CreatedAt != "" {
		m.CreatedAt = types.StringValue(p.CreatedAt)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// importFrom fills the arguments the list endpoints return when the push
// is imported (the payload, passphrase and files never come back).
func (m *pushModel) importFrom(p *apiPush) {
	m.URLToken = types.StringValue(p.URLToken)
	m.Kind = types.StringValue("text")
	m.Name = types.StringValue(deref(p.Name))
	m.Note = types.StringValue(deref(p.Note))
	m.Passphrase = types.StringValue("")
	m.ExpireAfterDays = types.Int64PointerValue(p.ExpireAfterDays)
	m.ExpireAfterDuration = types.Int64PointerValue(p.ExpireAfterDuration)
	m.ExpireAfterViews = types.Int64PointerValue(p.ExpireAfterViews)
	m.DeletableByViewer = types.BoolPointerValue(p.DeletableByViewer)
	m.RetrievalStep = types.BoolPointerValue(p.RetrievalStep)
	m.AccountID = types.Int64Value(0)
	m.RecreateOnExpiry = types.BoolValue(false)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (r *pushResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	noUpdate(ctx, req, resp)
}

func (r *pushResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m pushModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := doJSON(ctx, r.client, http.MethodDelete, pushPath(m.ID.ValueString()), nil, nil, nil)
	r.client.pushes.reset()
	switch {
	case err == nil, isAPINotFound(err):
	case m.Expired.ValueBool():
		// already expired: nothing left to delete
	case statusOf(err) == http.StatusUnauthorized || statusOf(err) == http.StatusForbidden || statusOf(err) == http.StatusUnprocessableEntity:
		resp.Diagnostics.AddWarning("The push was not expired",
			fmt.Sprintf("%s\n\nThe push was removed from the state but stays reachable until it expires by itself. Only its creator (with "+
				"the API token it was created with) can expire it, or anyone when deletable_by_viewer is true.", err))
	default:
		resp.Diagnostics.AddError("Unable to expire the push", err.Error())
	}
}

func (r *pushResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- shared by pushes and requests ---------------------------------------------

func setString(fields map[string]string, key, v string) {
	if v != "" {
		fields[key] = v
	}
}

func setInt64(fields map[string]string, key string, v types.Int64) {
	if !v.IsNull() && !v.IsUnknown() {
		fields[key] = strconv.FormatInt(v.ValueInt64(), 10)
	}
}

func setBool(fields map[string]string, key string, v types.Bool) {
	if !v.IsNull() && !v.IsUnknown() {
		fields[key] = strconv.FormatBool(v.ValueBool())
	}
}

// createObject sends POST {"<wrapper>": {...}, "workspace_id": ...} as JSON,
// or as multipart/form-data (<wrapper>[field], <wrapper>[files][]) with files.
func createObject[T any](ctx context.Context, c *APIClient, p, wrapper string, fields map[string]string, workspace string, files []string) (*T, error) {
	var out T
	if len(files) > 0 {
		form := map[string]string{}
		for k, v := range fields {
			form[wrapper+"["+k+"]"] = v
		}
		if workspace != "" {
			form["workspace_id"] = workspace
		}
		if err := doMultipart(ctx, c, http.MethodPost, p, form, wrapper+"[files][]", files, &out); err != nil {
			return nil, err
		}
		return &out, nil
	}
	body := map[string]any{}
	inner := map[string]any{}
	for k, v := range fields {
		inner[k] = typedField(k, v)
	}
	body[wrapper] = inner
	if workspace != "" {
		body["workspace_id"] = workspace
	}
	if err := doJSON(ctx, c, http.MethodPost, p, nil, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// numericFields are sent as JSON numbers, boolFields as JSON booleans.
var (
	numericFields = map[string]bool{"expire_after_days": true, "expire_after_duration": true, "expire_after_views": true, "close_after_duration": true}
	boolFields    = map[string]bool{"deletable_by_viewer": true, "retrieval_step": true, "notify_recipients": true, "authenticated_recipients": true, "include_requestor": true, "response_file_attachments": true}
)

func typedField(k, v string) any {
	switch {
	case numericFields[k]:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	case boolFields[k]:
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return v
}

// proOnlyWarnings warns about arguments an open-source instance ignores.
func proOnlyWarnings(ctx context.Context, c *APIClient, typeName string, set map[string]bool, diags *diag.Diagnostics) {
	var names []string
	for _, k := range sortedKeys(set) {
		if set[k] {
			names = append(names, k)
		}
	}
	if len(names) == 0 || c == nil {
		return
	}
	v, err := c.Version(ctx)
	if err != nil || v.pro() {
		return
	}
	diags.AddWarning("Arguments ignored by the open-source edition",
		fmt.Sprintf("%s: %v are features of commercial instances (pwpush.com and Password Pusher Pro); this instance (%s %s) ignores them.",
			typeName, names, v.Edition, v.ApplicationVersion))
}
