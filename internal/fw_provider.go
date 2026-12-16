package internal

import (
	"context"
	"os"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The provider, served by terraform-plugin-framework (see server.go). Up to
// v0.1.2 it was served by terraform-plugin-sdk/v2 and used API v1; the
// provider block, the pwpush_push schema, the state and the import ID stayed
// compatible (schema_compat_test.go checks the schemas, the
// *_UpgradeFromV012 tests the state).

var (
	_ provider.Provider                       = (*frameworkProvider)(nil)
	_ provider.ProviderWithActions            = (*frameworkProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*frameworkProvider)(nil)
	_ provider.ProviderWithListResources      = (*frameworkProvider)(nil)
)

// NewFrameworkProvider returns the provider.
func NewFrameworkProvider() provider.Provider {
	return &frameworkProvider{}
}

type frameworkProvider struct{}

type frameworkProviderModel struct {
	Endpoint       types.String `tfsdk:"endpoint"`
	Email          types.String `tfsdk:"email"`
	Token          types.String `tfsdk:"token"`
	SkipSSLVerify  types.Bool   `tfsdk:"skip_ssl_verify"`
	CACertFile     types.String `tfsdk:"ca_cert_file"`
	CustomHeaders  types.Map    `tfsdk:"custom_headers"`
	MaxRetries     types.Int64  `tfsdk:"max_retries"`
	RequestTimeout types.String `tfsdk:"request_timeout"`
}

func (p *frameworkProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "pwpush"
}

// defaultEndpoint is the instance the provider talks to without endpoint.
const defaultEndpoint = "https://pwpush.com"

func (p *frameworkProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Shares secrets through Password Pusher (pwpush.com, its regional instances and self-hosted instances, " +
			"open-source and Pro) with the Password Pusher API v2.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional: true,
				Description: "Base URL of the Password Pusher instance, e.g. https://eu.pwpush.com or https://pwpush.example.com. " +
					"Can be set with PWPUSH_ENDPOINT. Defaults to " + defaultEndpoint + ".",
				Validators: []validator.String{httpURLValidator{}},
			},
			"email": schema.StringAttribute{
				Optional: true,
				Description: "Not used any more: API v2 authenticates with the API token alone. Kept so configurations written for " +
					"v0.x stay valid. Can be set with PWPUSH_EMAIL.",
				DeprecationMessage: "API v2 authenticates with the token alone; remove email.",
			},
			"token": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				Description: "API token of your Password Pusher account (on the instance: your account > API Token), sent as " +
					"Authorization: Bearer. Without it the provider creates anonymous pushes (where the instance allows them) and " +
					"cannot refresh, list or audit pushes. Can be set with PWPUSH_TOKEN.",
			},
			"skip_ssl_verify": schema.BoolAttribute{
				Optional:    true,
				Description: "Skip the verification of the instance's TLS certificate (self-signed certificates). Can be set with PWPUSH_SKIP_SSL_VERIFY. Defaults to false.",
			},
			"ca_cert_file": schema.StringAttribute{
				Optional:    true,
				Description: "Path to a PEM file with the CA certificate(s) that signed the instance's TLS certificate, instead of skipping the verification. Can be set with PWPUSH_CA_CERT_FILE.",
			},
			"custom_headers": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Headers added to every request (e.g. for an authenticating proxy in front of the instance).",
			},
			"max_retries": schema.Int64Attribute{
				Optional:   true,
				Validators: []validator.Int64{int64validator.Between(0, 10)},
				Description: "How many times a request that failed transiently is retried, with exponential backoff (1s, 2s, 4s, ...). " +
					"Only retries that cannot create a push twice are made: a refused connection and the rate limiter (429) for any " +
					"method, 503 for GET/PATCH/DELETE, and 500/502/504 or a dropped connection for GET only. 0 disables retries. " +
					"Can be set with PWPUSH_MAX_RETRIES. Defaults to 5.",
			},
			"request_timeout": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{durationValidator{}},
				Description: "Time limit of a single request, as a Go duration (e.g. \"2m\"). Empty (the default) sets no limit; " +
					"requests are still cancelled when the Terraform operation is. Can be set with PWPUSH_REQUEST_TIMEOUT.",
			},
		},
	}
}

const defaultMaxRetries = 5

// Configure applies the environment defaults (PWPUSH_*) and hands every
// resource, data source, action and ephemeral resource the shared *APIClient.
func (p *frameworkProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var m frameworkProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg := providerConfig{
		Endpoint:       stringOrEnv(m.Endpoint, "PWPUSH_ENDPOINT"),
		Token:          stringOrEnv(m.Token, "PWPUSH_TOKEN"),
		CACertFile:     stringOrEnv(m.CACertFile, "PWPUSH_CA_CERT_FILE"),
		RequestTimeout: stringOrEnv(m.RequestTimeout, "PWPUSH_REQUEST_TIMEOUT"),
		SkipSSLVerify:  m.SkipSSLVerify.ValueBool(),
		MaxRetries:     defaultMaxRetries,
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	if m.SkipSSLVerify.IsNull() {
		cfg.SkipSSLVerify, _ = strconv.ParseBool(os.Getenv("PWPUSH_SKIP_SSL_VERIFY"))
	}
	if !m.MaxRetries.IsNull() {
		cfg.MaxRetries = int(m.MaxRetries.ValueInt64())
	} else if v, err := strconv.Atoi(os.Getenv("PWPUSH_MAX_RETRIES")); err == nil && v >= 0 {
		cfg.MaxRetries = v
	}
	if !m.CustomHeaders.IsNull() && !m.CustomHeaders.IsUnknown() {
		resp.Diagnostics.Append(m.CustomHeaders.ElementsAs(ctx, &cfg.CustomHeaders, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	client, err := newAPIClient(cfg)
	if err != nil {
		resp.Diagnostics.AddError("Unable to configure the Password Pusher client", err.Error())
		return
	}
	resp.ResourceData = client
	resp.DataSourceData = client
	resp.ActionData = client
	resp.EphemeralResourceData = client
	resp.ListResourceData = client
}

func stringOrEnv(v types.String, env string) string {
	if !v.IsNull() && !v.IsUnknown() {
		return v.ValueString()
	}
	return os.Getenv(env)
}

func (p *frameworkProvider) Resources(_ context.Context) []func() resource.Resource {
	return frameworkResources
}

func (p *frameworkProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return frameworkDataSources
}

func (p *frameworkProvider) Actions(_ context.Context) []func() action.Action {
	return frameworkActions
}

func (p *frameworkProvider) ListResources(_ context.Context) []func() list.ListResource {
	return frameworkListResources
}

func (p *frameworkProvider) EphemeralResources(_ context.Context) []func() ephemeral.EphemeralResource {
	return frameworkEphemeralResources
}
