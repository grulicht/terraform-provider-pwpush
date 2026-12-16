package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

// stringListValue builds a list(string); an empty input gives an empty list.
func stringListValue(values []string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

// stringOrNull keeps a null for an empty string.
func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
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

// --- resources ---------------------------------------------------------------

// noUpdate is the Update of resources whose every argument requires
// replacement: Terraform never calls it with a change to apply, only to copy
// the planned computed values.
func noUpdate(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.State.Raw = req.Plan.Raw
}

// bigFloat converts a float for a types.Number.
func bigFloat(f float64) *big.Float { return big.NewFloat(f) }
