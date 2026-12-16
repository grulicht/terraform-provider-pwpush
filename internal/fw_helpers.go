package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Shared helpers of the resources and data sources. Add a helper here only
// when more than one type needs it, and check for an existing one first.

// configuredClient returns the *APIClient the provider's Configure handed a
// resource or data source. It is nil before the provider is configured
// (Terraform validates configurations before that).
func configuredClient(providerData any, diags *diag.Diagnostics) *APIClient {
	if providerData == nil {
		return nil
	}
	client, ok := providerData.(*APIClient)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("expected *APIClient, got %T", providerData))
		return nil
	}
	return client
}

// writeOnlyConfigString reads a write-only attribute, which only the
// configuration carries (never the plan or the state). "" when unset.
func writeOnlyConfigString(ctx context.Context, config tfsdk.Config, p path.Path, diags *diag.Diagnostics) string {
	var v types.String
	diags.Append(config.GetAttribute(ctx, p, &v)...)
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

// nowRFC3339 is the "timestamp" the action resources record.
func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// nowCompact is the ID v1.0.0 gave the action resources.
func nowCompact() string { return time.Now().UTC().Format("20060102T150405Z") }

// stringList reads a list(string) into trimmed, non-empty strings (nil for
// null or unknown).
func stringList(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var raw []string
	diags.Append(l.ElementsAs(ctx, &raw, false)...)
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// int64List reads a list(number) (nil for null or unknown).
func int64List(ctx context.Context, l types.List, diags *diag.Diagnostics) []int64 {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []int64
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

// int64Strings formats numbers for a Password Pusher id list.
func int64Strings(in []int64) []string {
	out := make([]string, 0, len(in))
	for _, n := range in {
		out = append(out, fmt.Sprint(n))
	}
	return out
}

// stringListValue builds a list(string); an empty input gives an empty list.
func stringListValue(values []string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

// int64ListValue builds a list(number); an empty input gives an empty list.
func int64ListValue(values []int64) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.Int64Value(v))
	}
	return types.ListValueMust(types.Int64Type, elems)
}

// stringOrNull keeps a null for an empty string.
func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// boolQuery formats a bool for a query parameter.
func boolQuery(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// values builds url.Values from pairs, skipping empty values.
func values(pairs ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	return q
}

// --- JSON documents ----------------------------------------------------------

// normalizeJSON re-encodes a JSON document compactly with sorted keys.
func normalizeJSON(s string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// jsonEqual reports whether two JSON documents hold the same value.
func jsonEqual(a, b string) bool {
	var va, vb any
	if json.Unmarshal([]byte(a), &va) != nil || json.Unmarshal([]byte(b), &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// jsonValidator checks a string holds a JSON document.
type jsonValidator struct{}

func (jsonValidator) Description(context.Context) string { return "value must be a JSON document" }

func (v jsonValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (jsonValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var v any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &v); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON", err.Error())
	}
}

// semanticEqual is a plan modifier that keeps the prior state value when the
// configuration says the same thing in another form (JSON key order and
// whitespace, the indentation Password Pusher gives XML it stores), so Read normalizing
// the document never plans an update.
type semanticEqual struct {
	equal func(a, b string) bool
	what  string
}

func (m semanticEqual) Description(context.Context) string {
	return "keeps the stored value when the configuration holds an equivalent " + m.what
}

func (m semanticEqual) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m semanticEqual) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if m.equal(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

func jsonSemanticEqual() planmodifier.String {
	return semanticEqual{equal: jsonEqual, what: "JSON document"}
}

func textSemanticEqual() planmodifier.String {
	return semanticEqual{equal: func(a, b string) bool { return normalizeLines(a) == normalizeLines(b) }, what: "text (ignoring indentation and blank lines)"}
}

// normalizeLines drops indentation, trailing spaces and blank lines: Password Pusher
// re-indents agent.conf and the manager configuration it stores.
func normalizeLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n")
}

// keepStateText returns the prior value when the API answers the same text in
// another layout, so state keeps what the configuration says.
func keepStateText(prior types.String, remote string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && normalizeLines(prior.ValueString()) == normalizeLines(remote) {
		return prior
	}
	return types.StringValue(remote)
}

// keepStateJSON returns the prior value when the API answers an equal JSON
// document, so state keeps what the configuration says.
func keepStateJSON(prior types.String, remote string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && jsonEqual(prior.ValueString(), remote) {
		return prior
	}
	return types.StringValue(remote)
}

// --- validators --------------------------------------------------------------

// durationValidator: an empty string or a non-negative Go duration ("90s").
type durationValidator struct{}

func (durationValidator) Description(context.Context) string {
	return "value must be a non-negative duration such as \"90s\" or \"2m\""
}

func (v durationValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (durationValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueString() == "" {
		return
	}
	d, err := time.ParseDuration(req.ConfigValue.ValueString())
	if err != nil || d < 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid duration", fmt.Sprintf("%q is not a non-negative Go duration such as \"90s\"", req.ConfigValue.ValueString()))
	}
}

// httpURLValidator requires a URL with an http or https scheme and a host.
type httpURLValidator struct{}

func (httpURLValidator) Description(context.Context) string {
	return "value must be a URL with an http or https scheme and a host"
}

func (v httpURLValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (httpURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	v := req.ConfigValue.ValueString()
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid URL", fmt.Sprintf("expected an http or https URL with a host, got %q", v))
	}
}

// --- action resources --------------------------------------------------------

// noUpdate is the Update of resources whose every argument requires
// replacement: Terraform never calls it with a change to apply, only to copy
// the planned computed values.
func noUpdate(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.State.Raw = req.Plan.Raw
}

// bigFloat converts a float for a types.Number.
func bigFloat(f float64) *big.Float { return big.NewFloat(f) }
