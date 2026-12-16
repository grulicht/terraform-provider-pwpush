package internal

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The ephemeral resources (Terraform 1.10+, OpenTofu 1.11+): secrets that
// exist for one run and are written neither to the plan nor to the state.

type ephemeralBase struct{ client *APIClient }

func (e *ephemeralBase) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (e *ephemeralBase) ephemeralClient(diags *diag.Diagnostics) *APIClient {
	if e.client == nil {
		diags.AddError("Provider not configured", "The pwpush provider has not been configured yet, so the ephemeral resource cannot be opened.")
	}
	return e.client
}

var fileTypes = map[string]attr.Type{
	"filename":     types.StringType,
	"content_type": types.StringType,
	"url":          types.StringType,
}

type fileItem struct {
	Filename    types.String `tfsdk:"filename"`
	ContentType types.String `tfsdk:"content_type"`
	URL         types.String `tfsdk:"url"`
}

func filesValue(ctx context.Context, files []apiFile, diags *diag.Diagnostics) types.List {
	out := make([]fileItem, 0, len(files))
	for _, f := range files {
		out = append(out, fileItem{Filename: types.StringValue(f.Filename), ContentType: types.StringValue(f.ContentType), URL: types.StringValue(f.URL)})
	}
	l, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: fileTypes}, out)
	diags.Append(d...)
	return l
}

// --- ephemeral pwpush_password -------------------------------------------------

var _ ephemeral.EphemeralResourceWithConfigure = (*passwordEphemeral)(nil)

func newPasswordEphemeral() ephemeral.EphemeralResource { return &passwordEphemeral{} }

type passwordEphemeral struct{ ephemeralBase }

type passwordModel struct {
	Type           types.String `tfsdk:"type"`
	Count          types.Int64  `tfsdk:"results_count"`
	Length         types.Int64  `tfsdk:"length"`
	Language       types.String `tfsdk:"language"`
	Uppercase      types.Bool   `tfsdk:"uppercase"`
	Lowercase      types.Bool   `tfsdk:"lowercase"`
	Digits         types.Bool   `tfsdk:"digits"`
	Symbols        types.Bool   `tfsdk:"symbols"`
	AvoidAmbiguous types.Bool   `tfsdk:"avoid_ambiguous"`
	MinDigits      types.Int64  `tfsdk:"min_digits"`
	MinSymbols     types.Int64  `tfsdk:"min_symbols"`
	Charset        types.String `tfsdk:"charset"`
	WordCount      types.Int64  `tfsdk:"word_count"`
	Separator      types.String `tfsdk:"separator"`
	Capitalize     types.Bool   `tfsdk:"capitalize"`
	Number         types.Bool   `tfsdk:"number"`
	Symbol         types.Bool   `tfsdk:"symbol"`
	Result         types.String `tfsdk:"result"`
	Results        types.List   `tfsdk:"results"`
	EntropyBits    types.Number `tfsdk:"entropy_bits"`
}

func (e *passwordEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_password"
}

func (e *passwordEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	optBool := func(d string) schema.BoolAttribute { return schema.BoolAttribute{Optional: true, Description: d} }
	optInt := func(d string, v ...validator.Int64) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, Description: d, Validators: v}
	}
	resp.Schema = schema.Schema{
		Description: "Generates a password, passphrase or PIN with the instance's generator (POST /api/v2/generate), without writing " +
			"it to the plan or the state: pass result to payload_wo of pwpush_push, or to a write-only argument of another provider. " +
			"Unset options take the instance's defaults.",
		Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{
				Optional: true, Description: "\"password\" (the default), \"passphrase\" or \"pin\".",
				Validators: []validator.String{stringvalidator.OneOf("password", "passphrase", "pin")},
			},
			"results_count":   optInt("How many values to generate (1-10; count is a reserved name). Defaults to 1.", int64validator.Between(1, 10)),
			"length":          optInt("Length of a password or PIN.", int64validator.AtLeast(1)),
			"language":        schema.StringAttribute{Optional: true, Description: "Word list language of a passphrase (see features of pwpush_version)."},
			"uppercase":       optBool("Use uppercase letters (password)."),
			"lowercase":       optBool("Use lowercase letters (password)."),
			"digits":          optBool("Use digits (password)."),
			"symbols":         optBool("Use symbols (password)."),
			"avoid_ambiguous": optBool("Leave out characters that look alike, such as 0 and O (password)."),
			"min_digits":      optInt("Least number of digits (password).", int64validator.AtLeast(0)),
			"min_symbols":     optInt("Least number of symbols (password).", int64validator.AtLeast(0)),
			"charset":         schema.StringAttribute{Optional: true, Description: "Characters to pick from, instead of the classes above (password)."},
			"word_count":      optInt("Number of words (passphrase).", int64validator.AtLeast(1)),
			"separator":       schema.StringAttribute{Optional: true, Description: "Separator between the words (passphrase)."},
			"capitalize":      optBool("Capitalize the words (passphrase)."),
			"number":          optBool("Add a number (passphrase)."),
			"symbol":          optBool("Add a symbol (passphrase)."),
			"result":          schema.StringAttribute{Computed: true, Sensitive: true, Description: "The first generated value."},
			"results":         schema.ListAttribute{Computed: true, Sensitive: true, ElementType: types.StringType, Description: "All generated values."},
			"entropy_bits":    schema.NumberAttribute{Computed: true, Description: "Estimated entropy of one value, in bits."},
		},
	}
}

func (e *passwordEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var m passwordModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	c := e.ephemeralClient(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{}
	for k, v := range map[string]types.String{"type": m.Type, "language": m.Language, "charset": m.Charset, "separator": m.Separator} {
		if !v.IsNull() && !v.IsUnknown() {
			body[k] = v.ValueString()
		}
	}
	for k, v := range map[string]types.Int64{"count": m.Count, "length": m.Length, "min_digits": m.MinDigits, "min_symbols": m.MinSymbols, "word_count": m.WordCount} {
		if !v.IsNull() && !v.IsUnknown() {
			body[k] = v.ValueInt64()
		}
	}
	for k, v := range map[string]types.Bool{
		"uppercase": m.Uppercase, "lowercase": m.Lowercase, "digits": m.Digits, "symbols": m.Symbols, "avoid_ambiguous": m.AvoidAmbiguous,
		"capitalize": m.Capitalize, "number": m.Number, "symbol": m.Symbol,
	} {
		if !v.IsNull() && !v.IsUnknown() {
			body[k] = v.ValueBool()
		}
	}
	var out struct {
		Type        string   `json:"type"`
		EntropyBits float64  `json:"entropy_bits"`
		Results     []string `json:"results"`
	}
	if err := doJSON(ctx, c, http.MethodPost, "/generate", nil, body, &out); err != nil {
		resp.Diagnostics.AddError("Unable to generate the password", err.Error())
		return
	}
	if len(out.Results) == 0 {
		resp.Diagnostics.AddError("Unable to generate the password", "the instance returned no result")
		return
	}
	m.Result = types.StringValue(out.Results[0])
	m.Results = stringListValue(out.Results)
	m.EntropyBits = types.NumberValue(bigFloat(out.EntropyBits))
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}

// --- ephemeral pwpush_push_secret ----------------------------------------------

var _ ephemeral.EphemeralResourceWithConfigure = (*pushSecretEphemeral)(nil)

func newPushSecretEphemeral() ephemeral.EphemeralResource { return &pushSecretEphemeral{} }

type pushSecretEphemeral struct{ ephemeralBase }

type pushSecretModel struct {
	URLToken       types.String `tfsdk:"url_token"`
	Passphrase     types.String `tfsdk:"passphrase"`
	Payload        types.String `tfsdk:"payload"`
	Files          types.List   `tfsdk:"files"`
	Expired        types.Bool   `tfsdk:"expired"`
	ViewsRemaining types.Int64  `tfsdk:"views_remaining"`
}

func (e *pushSecretEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_push_secret"
}

func (e *pushSecretEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Retrieves the secret of a push (GET /api/v2/pushes/:url_token), e.g. a secret someone pushed to you, without " +
			"writing it to the plan or the state. Every run (plan and apply each open it) counts as a view and may expire the push, " +
			"except for its creator: views with the API token that created the push are not counted.",
		Attributes: map[string]schema.Attribute{
			"url_token":       schema.StringAttribute{Required: true, Description: "URL token of the push (the last part of its secret URL)."},
			"passphrase":      schema.StringAttribute{Optional: true, Sensitive: true, Description: "Passphrase of the push, when it has one."},
			"payload":         schema.StringAttribute{Computed: true, Sensitive: true, Description: "The secret; null when the push has expired."},
			"files":           schema.ListAttribute{Computed: true, ElementType: types.ObjectType{AttrTypes: fileTypes}, Description: "Attached files with their download URLs."},
			"expired":         schema.BoolAttribute{Computed: true, Description: "Whether the push has expired (with this view, or before)."},
			"views_remaining": schema.Int64Attribute{Computed: true, Description: "Views left after this one."},
		},
	}
}

func (e *pushSecretEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var m pushSecretModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	c := e.ephemeralClient(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := retrieve[apiPush](ctx, c, pushPath(m.URLToken.ValueString()), m.Passphrase.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to retrieve the push", err.Error())
		return
	}
	m.Payload = types.StringPointerValue(p.Payload)
	m.Files = filesValue(ctx, p.Files, &resp.Diagnostics)
	m.Expired = types.BoolValue(p.Expired || p.Deleted)
	m.ViewsRemaining = types.Int64PointerValue(p.ViewsRemaining)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}

// --- ephemeral pwpush_request_response -----------------------------------------

var _ ephemeral.EphemeralResourceWithConfigure = (*requestResponseEphemeral)(nil)

func newRequestResponseEphemeral() ephemeral.EphemeralResource { return &requestResponseEphemeral{} }

type requestResponseEphemeral struct{ ephemeralBase }

type requestResponseModel struct {
	URLToken   types.String `tfsdk:"url_token"`
	Passphrase types.String `tfsdk:"passphrase"`
	State      types.String `tfsdk:"state"`
	Request    types.String `tfsdk:"request"`
	Response   types.String `tfsdk:"response"`
	Files      types.List   `tfsdk:"files"`
}

func (e *requestResponseEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_request_response"
}

func (e *requestResponseEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Retrieves a request (GET /api/v2/requests/:url_token, commercial instances): the answer once the recipient " +
			"responded (state \"ready\"), the request text while it is open. Nothing is written to the plan or the state; every run " +
			"counts as a view.",
		Attributes: map[string]schema.Attribute{
			"url_token":  schema.StringAttribute{Required: true, Description: "URL token of the request (e.g. pwpush_request.x.id)."},
			"passphrase": schema.StringAttribute{Optional: true, Sensitive: true, Description: "Passphrase of the request, when it has one."},
			"state":      schema.StringAttribute{Computed: true, Description: "\"open\", \"ready\" or \"closed\"."},
			"request":    schema.StringAttribute{Computed: true, Description: "The request text; null once answered."},
			"response":   schema.StringAttribute{Computed: true, Sensitive: true, Description: "The answer; null until the recipient responds."},
			"files":      schema.ListAttribute{Computed: true, ElementType: types.ObjectType{AttrTypes: fileTypes}, Description: "Attached files with their download URLs."},
		},
	}
}

func (e *requestResponseEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var m requestResponseModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	c := e.ephemeralClient(&resp.Diagnostics)
	if resp.Diagnostics.HasError() || !requireFeature(ctx, c, "pwpush_request_response", "requests", &resp.Diagnostics) {
		return
	}
	r, err := retrieve[apiRequest](ctx, c, requestPath(m.URLToken.ValueString()), m.Passphrase.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to retrieve the request", err.Error())
		return
	}
	m.State = types.StringValue(r.State)
	m.Request = types.StringPointerValue(r.Request)
	m.Response = types.StringPointerValue(r.Response)
	m.Files = filesValue(ctx, r.Files, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
}
