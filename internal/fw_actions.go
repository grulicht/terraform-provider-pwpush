package internal

import (
	"context"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The actions (Terraform 1.14+): one-off operations on pushes and requests
// that Terraform does not keep in the state, e.g.
//
//	action "pwpush_push_expire" "leaked" {
//	  config { url_token = "fkwjfvhall92" }
//	}

type actionBase struct{ client *APIClient }

func (a *actionBase) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (a *actionBase) ready(resp *action.InvokeResponse) bool {
	if a.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The pwpush provider was not configured before the action was invoked.")
		return false
	}
	return true
}

func progress(resp *action.InvokeResponse, msg string) {
	if resp.SendProgress != nil {
		resp.SendProgress(action.InvokeProgressEvent{Message: msg})
	}
}

// --- pwpush_push_expire ------------------------------------------------------------

var _ action.ActionWithConfigure = (*pushExpireAction)(nil)

func newPushExpireAction() action.Action { return &pushExpireAction{} }

type pushExpireAction struct{ actionBase }

type pushExpireModel struct {
	URLToken types.String `tfsdk:"url_token"`
}

func (a *pushExpireAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_push_expire"
}

func (a *pushExpireAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Expires a push now (DELETE /api/v2/pushes/:url_token) and deletes its payload and files, e.g. a push that " +
			"leaked or that Terraform does not manage. Needs the API token of its creator, unless the push is deletable by viewers. " +
			"A push that is already gone is not an error.",
		Attributes: map[string]schema.Attribute{
			"url_token": schema.StringAttribute{Required: true, Description: "URL token of the push."},
		},
	}
}

func (a *pushExpireAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var m pushExpireModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !a.ready(resp) {
		return
	}
	err := doJSON(ctx, a.client, http.MethodDelete, pushPath(m.URLToken.ValueString()), nil, nil, nil)
	a.client.pushes.reset()
	switch {
	case err == nil:
		progress(resp, fmt.Sprintf("Push %s expired.", m.URLToken.ValueString()))
	case isAPINotFound(err):
		progress(resp, fmt.Sprintf("Push %s does not exist (any more).", m.URLToken.ValueString()))
	default:
		resp.Diagnostics.AddError("Unable to expire the push", err.Error())
	}
}

// --- pwpush_request_close ----------------------------------------------------------

var _ action.ActionWithConfigure = (*requestCloseAction)(nil)

func newRequestCloseAction() action.Action { return &requestCloseAction{} }

type requestCloseAction struct{ actionBase }

func (a *requestCloseAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_request_close"
}

func (a *requestCloseAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Closes a request now (DELETE /api/v2/requests/:url_token, commercial instances) and deletes its content. " +
			"Needs the API token of its creator. A request that is already gone is not an error.",
		Attributes: map[string]schema.Attribute{
			"url_token": schema.StringAttribute{Required: true, Description: "URL token of the request."},
		},
	}
}

func (a *requestCloseAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var m pushExpireModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !a.ready(resp) || !requireFeature(ctx, a.client, "pwpush_request_close", "requests", &resp.Diagnostics) {
		return
	}
	err := doJSON(ctx, a.client, http.MethodDelete, requestPath(m.URLToken.ValueString()), nil, nil, nil)
	a.client.requests.reset()
	switch {
	case err == nil:
		progress(resp, fmt.Sprintf("Request %s closed.", m.URLToken.ValueString()))
	case isAPINotFound(err):
		progress(resp, fmt.Sprintf("Request %s does not exist (any more).", m.URLToken.ValueString()))
	default:
		resp.Diagnostics.AddError("Unable to close the request", err.Error())
	}
}

// --- pwpush_request_respond --------------------------------------------------------

var _ action.ActionWithConfigure = (*requestRespondAction)(nil)

func newRequestRespondAction() action.Action { return &requestRespondAction{} }

type requestRespondAction struct{ actionBase }

type requestRespondModel struct {
	URLToken   types.String `tfsdk:"url_token"`
	Passphrase types.String `tfsdk:"passphrase"`
	Response   types.String `tfsdk:"response"`
	Files      types.List   `tfsdk:"files"`
}

func (a *requestRespondAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_request_respond"
}

func (a *requestRespondAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Answers a request someone sent you (PATCH /api/v2/requests/:url_token/respond, commercial instances), e.g. " +
			"with a credential Terraform just created. Only an open request takes an answer; it is \"ready\" afterwards. The answer " +
			"is not stored in the state (actions have none).",
		Attributes: map[string]schema.Attribute{
			"url_token":  schema.StringAttribute{Required: true, Description: "URL token of the request (the last part of its secret URL)."},
			"passphrase": schema.StringAttribute{Optional: true, Description: "Passphrase of the request, when it has one."},
			"response": schema.StringAttribute{
				Required: true, Description: "The answer.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"files": schema.ListAttribute{
				Optional: true, ElementType: types.StringType, Description: "Paths of local files to attach to the answer.",
				Validators: []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
		},
	}
}

func (a *requestRespondAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var m requestRespondModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !a.ready(resp) || !requireFeature(ctx, a.client, "pwpush_request_respond", "requests", &resp.Diagnostics) {
		return
	}
	files := stringList(ctx, m.Files, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	p := requestPath(m.URLToken.ValueString(), "respond")
	var err error
	if len(files) > 0 {
		form := map[string]string{"request[response]": m.Response.ValueString()}
		if pp := m.Passphrase.ValueString(); pp != "" {
			form["passphrase"] = pp
		}
		err = doMultipart(ctx, a.client, http.MethodPatch, p, form, "request[files][]", files, nil)
	} else {
		body := map[string]any{"request": map[string]any{"response": m.Response.ValueString()}}
		if pp := m.Passphrase.ValueString(); pp != "" {
			body["passphrase"] = pp
		}
		err = doJSON(ctx, a.client, http.MethodPatch, p, nil, body, nil)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to respond to the request", err.Error())
		return
	}
	progress(resp, fmt.Sprintf("Request %s answered.", m.URLToken.ValueString()))
}
