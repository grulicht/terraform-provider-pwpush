package internal

import (
	"context"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// pwpush_request: a request (POST /api/v2/requests, commercial instances): a
// secret URL where the recipient answers with a secret for the requestor.
// Destroying it closes it (DELETE).

var (
	_ resource.ResourceWithConfigure   = (*requestResource)(nil)
	_ resource.ResourceWithImportState = (*requestResource)(nil)
)

func newRequestResource() resource.Resource { return &requestResource{} }

type requestResource struct{ client *APIClient }

type requestModel struct {
	ID                      types.String `tfsdk:"id"`
	Request                 types.String `tfsdk:"request"`
	Name                    types.String `tfsdk:"name"`
	Note                    types.String `tfsdk:"note"`
	Passphrase              types.String `tfsdk:"passphrase"`
	CloseAfterDuration      types.Int64  `tfsdk:"close_after_duration"`
	RetrievalStep           types.Bool   `tfsdk:"retrieval_step"`
	IncludeRequestor        types.Bool   `tfsdk:"include_requestor"`
	ResponseFileAttachments types.Bool   `tfsdk:"response_file_attachments"`
	Files                   types.List   `tfsdk:"files"`
	NotifyEmailsTo          types.String `tfsdk:"notify_emails_to"`
	NotifyEmailsToLocale    types.String `tfsdk:"notify_emails_to_locale"`
	NotifyRecipients        types.Bool   `tfsdk:"notify_recipients"`
	AuthenticatedRecipient  types.Bool   `tfsdk:"authenticated_recipients"`
	WorkspaceID             types.String `tfsdk:"workspace_id"`
	RecreateOnClose         types.Bool   `tfsdk:"recreate_on_close"`
	URLToken                types.String `tfsdk:"url_token"`
	HTMLURL                 types.String `tfsdk:"html_url"`
	JSONURL                 types.String `tfsdk:"json_url"`
	State                   types.String `tfsdk:"state"`
	CloseAfterAt            types.String `tfsdk:"close_after_at"`
	DaysRemaining           types.Int64  `tfsdk:"days_remaining"`
	CreatedAt               types.String `tfsdk:"created_at"`
}

func (r *requestResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_request"
}

func (r *requestResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed: true, Description: "URL token of the request (the import ID).",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"request": schema.StringAttribute{
			Required: true, Description: "Text shown to the recipient: what you ask them for.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"name": replacedString("Name of the request, shown in the dashboard, notifications and e-mails."),
		"note": replacedString("Private note about the request, shown only to its creator."),
		"passphrase": func() schema.StringAttribute {
			a := replacedString("Passphrase the recipient has to enter to see the request.")
			a.Sensitive = true
			return a
		}(),
		"close_after_duration": replacedInt64("Time after which the request closes: "+durationValues+". Unset takes the instance's default.",
			int64validator.Between(0, 17)),
		"retrieval_step": replacedBool("Whether the recipient has to click through an extra page first, which keeps link scanners " +
			"from using up views. Unset takes the instance's default."),
		"include_requestor":         replacedBool("Whether the request shows who asked (your name and e-mail). Unset takes the instance's default."),
		"response_file_attachments": replacedBool("Whether the recipient may attach files to the answer. Unset takes the instance's default."),
		"files": schema.ListAttribute{
			Optional: true, ElementType: types.StringType,
			Description:   "Paths of local files to attach to the request. Changing the list creates a new request.",
			Validators:    []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
		},
		"recreate_on_close": schema.BoolAttribute{
			Optional: true, Computed: true,
			Description: "Create a new request when this one is closed (answered and retrieved, or timed out): the refresh removes " +
				"the closed request from the state. Defaults to false: a closed request stays in the state with state = \"closed\".",
			PlanModifiers: []planmodifier.Bool{compatDefault{def: types.BoolValue(false)}},
		},
		"url_token":      stableString("URL token of the request (same as id)."),
		"html_url":       stableString("Secret URL to send to the recipient."),
		"json_url":       stableString("Secret URL of the JSON form of the request."),
		"state":          stableString("State of the request: \"open\" (waiting for the answer), \"ready\" (answered) or \"closed\"."),
		"close_after_at": stableString("When the request closes (RFC 3339)."),
		"days_remaining": stableInt64("Whole days left before the request closes."),
		"created_at":     stableString("When the request was created (RFC 3339)."),
	}
	for k, v := range notifyAttributes("request") {
		attrs[k] = v
	}
	resp.Schema = schema.Schema{
		Description: "Creates a request (commercial instances: pwpush.com and Password Pusher Pro; needs an API token): a secret URL " +
			"where the recipient answers with a secret for you, e.g. to collect credentials from a customer. Read the answer with " +
			"the ephemeral pwpush_request_response. Destroying the request closes it.",
		Attributes: attrs,
	}
}

func (r *requestResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (r *requestResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m requestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !requireToken(r.client, "pwpush_request", &resp.Diagnostics) ||
		!requireFeature(ctx, r.client, "pwpush_request", "requests", &resp.Diagnostics) {
		return
	}
	files := stringList(ctx, m.Files, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	fields := map[string]string{"request": m.Request.ValueString()}
	setString(fields, "name", m.Name.ValueString())
	setString(fields, "note", m.Note.ValueString())
	setString(fields, "passphrase", m.Passphrase.ValueString())
	setString(fields, "notify_emails_to", m.NotifyEmailsTo.ValueString())
	setString(fields, "notify_emails_to_locale", m.NotifyEmailsToLocale.ValueString())
	setInt64(fields, "close_after_duration", m.CloseAfterDuration)
	setBool(fields, "retrieval_step", m.RetrievalStep)
	setBool(fields, "include_requestor", m.IncludeRequestor)
	setBool(fields, "response_file_attachments", m.ResponseFileAttachments)
	setBool(fields, "notify_recipients", m.NotifyRecipients)
	setBool(fields, "authenticated_recipients", m.AuthenticatedRecipient)

	out, err := createObject[apiRequest](ctx, r.client, "/requests", "request", fields, m.WorkspaceID.ValueString(), files)
	r.client.requests.reset()
	if err != nil {
		resp.Diagnostics.AddError("Unable to create the request", err.Error())
		return
	}
	m.ID = types.StringValue(out.URLToken)
	m.CloseAfterDuration = keepOrInt64(m.CloseAfterDuration, out.CloseAfterDuration)
	m.RetrievalStep = keepOrBool(m.RetrievalStep, out.RetrievalStep)
	m.IncludeRequestor = keepOrBool(m.IncludeRequestor, out.IncludeRequestor)
	m.ResponseFileAttachments = keepOrBool(m.ResponseFileAttachments, out.ResponseFileAttachments)
	if m.RecreateOnClose.IsUnknown() || m.RecreateOnClose.IsNull() {
		m.RecreateOnClose = types.BoolValue(false)
	}
	m.applyAPI(out, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (m *requestModel) applyAPI(r *apiRequest, closed bool) {
	m.URLToken = types.StringValue(r.URLToken)
	m.HTMLURL = types.StringValue(r.HTMLURL)
	m.JSONURL = types.StringValue(r.JSONURL)
	state := r.State
	if closed && state == "" {
		state = "closed"
	}
	m.State = types.StringValue(state)
	m.CloseAfterAt = types.StringPointerValue(r.CloseAfterAt)
	m.DaysRemaining = types.Int64PointerValue(r.DaysRemaining)
	m.CreatedAt = types.StringValue(r.CreatedAt)
}

func (r *requestResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m requestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !requireToken(r.client, "pwpush_request", &resp.Diagnostics) {
		return
	}
	it, closed, found, err := r.client.requests.lookup(ctx, r.client, m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the requests", err.Error())
		return
	}
	imported := m.HTMLURL.IsNull()
	if !found {
		if imported {
			resp.Diagnostics.AddError("Request not found", fmt.Sprintf("No request with URL token %q among the requests of the token's user.", m.ID.ValueString()))
			return
		}
		resp.State.RemoveResource(ctx)
		return
	}
	if (closed || it.State == "closed") && m.RecreateOnClose.ValueBool() {
		resp.State.RemoveResource(ctx)
		return
	}
	if imported {
		m.Request = types.StringPointerValue(it.Request)
		if m.Request.IsNull() {
			m.Request = types.StringValue("")
		}
		m.Name = types.StringPointerValue(it.Name)
		m.Note = types.StringPointerValue(it.Note)
		m.CloseAfterDuration = types.Int64PointerValue(it.CloseAfterDuration)
		m.RetrievalStep = types.BoolPointerValue(it.RetrievalStep)
		m.IncludeRequestor = types.BoolPointerValue(it.IncludeRequestor)
		m.ResponseFileAttachments = types.BoolPointerValue(it.ResponseFileAttachments)
		m.RecreateOnClose = types.BoolValue(false)
	}
	m.applyAPI(&it, closed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *requestResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	noUpdate(ctx, req, resp)
}

func (r *requestResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m requestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := doJSON(ctx, r.client, http.MethodDelete, requestPath(m.ID.ValueString()), nil, nil, nil)
	r.client.requests.reset()
	if err != nil && !isAPINotFound(err) && m.State.ValueString() != "closed" {
		resp.Diagnostics.AddError("Unable to close the request", err.Error())
	}
}

func (r *requestResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
