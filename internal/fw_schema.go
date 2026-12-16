package internal

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Schema building blocks shared by the resources. They keep the attribute
// kinds of v1.0.0 (SDKv2). An optional argument with a default is
// optional+computed with a compatDefault plan modifier: SDKv2 stored an unset
// argument as null or as its zero value depending on the resource, and both
// must plan no change.

func idAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func requiredString(description string, replace bool) schema.StringAttribute {
	a := schema.StringAttribute{Required: true, Description: description}
	if replace {
		a.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}
	}
	return a
}

// optionalString is an optional string stored as "" when unset, as v1.0.0 did.
func optionalString(description string, replace bool) schema.StringAttribute {
	return optionalStringDefault(description, "", replace)
}

func optionalStringDefault(description, def string, replace bool) schema.StringAttribute {
	a := schema.StringAttribute{
		Optional: true, Computed: true, Description: description,
		PlanModifiers: []planmodifier.String{compatDefault{def: types.StringValue(def)}},
	}
	if replace {
		a.PlanModifiers = append(a.PlanModifiers, stringplanmodifier.RequiresReplace())
	}
	return a
}

func optionalBool(description string, def, replace bool) schema.BoolAttribute {
	a := schema.BoolAttribute{
		Optional: true, Computed: true, Description: description,
		PlanModifiers: []planmodifier.Bool{compatDefault{def: types.BoolValue(def)}},
	}
	if replace {
		a.PlanModifiers = append(a.PlanModifiers, boolplanmodifier.RequiresReplace())
	}
	return a
}

// compatDefault plans the default of an argument the configuration leaves
// out, except that an existing resource keeps a null or default value it
// already has: state written by v1.0.0 holds either.
type compatDefault struct {
	def interface {
		attr.Value
		IsNull() bool
	}
}

func (m compatDefault) Description(context.Context) string {
	return fmt.Sprintf("defaults to %s when not configured", m.def)
}

func (m compatDefault) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m compatDefault) plan(config, state attr.Value, create bool) (attr.Value, bool) {
	if !config.IsNull() {
		return nil, false
	}
	if !create && (state.IsNull() || state.Equal(m.def)) {
		return state, true
	}
	return m.def, true
}

func (m compatDefault) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if v, ok := m.plan(req.ConfigValue, req.StateValue, req.State.Raw.IsNull()); ok {
		resp.PlanValue = v.(types.String)
	}
}

func (m compatDefault) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if v, ok := m.plan(req.ConfigValue, req.StateValue, req.State.Raw.IsNull()); ok {
		resp.PlanValue = v.(types.Bool)
	}
}

func (m compatDefault) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if v, ok := m.plan(req.ConfigValue, req.StateValue, req.State.Raw.IsNull()); ok {
		resp.PlanValue = v.(types.Int64)
	}
}

// compatEmptyList keeps an empty list in the state when the configuration
// leaves the list out: v0.x stored an unset list as null or as [].
type compatEmptyList struct{}

func (compatEmptyList) Description(context.Context) string {
	return "an unset list matches an empty one in the state"
}

func (m compatEmptyList) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (compatEmptyList) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.ConfigValue.IsNull() && !req.StateValue.IsNull() && len(req.StateValue.Elements()) == 0 {
		resp.PlanValue = req.StateValue
	}
}

func listRequiresReplace() planmodifier.List { return listplanmodifier.RequiresReplace() }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func stringListAttribute(description string, required, replace bool) schema.ListAttribute {
	a := schema.ListAttribute{ElementType: types.StringType, Required: required, Optional: !required, Description: description}
	if replace {
		a.PlanModifiers = []planmodifier.List{listplanmodifier.RequiresReplace()}
	}
	return a
}

func int64ListAttribute(description string, required, replace bool) schema.ListAttribute {
	a := schema.ListAttribute{ElementType: types.Int64Type, Required: required, Optional: !required, Description: description}
	if replace {
		a.PlanModifiers = []planmodifier.List{listplanmodifier.RequiresReplace()}
	}
	return a
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func computedInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: description}
}

func computedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: description}
}

// stableString is a computed string that keeps its value across plans.
func stableString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// Result attributes of the action resources (the Password Pusher answer to the last
// request), keyed by name.
func resultAttributes(subject string, withErrorCode bool) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"message":        computedString("Message Password Pusher returned for the request."),
		"total_affected": computedInt64("Number of " + subject + " the request succeeded for."),
		"total_failed":   computedInt64("Number of " + subject + " the request failed for."),
		"timestamp":      computedString("UTC time (RFC 3339) the request was sent."),
	}
	if withErrorCode {
		attrs["error_code"] = computedInt64("Password Pusher \"error\" code of the answer: 0 when every item succeeded, 1 when some failed, 2 when all failed.")
	}
	return attrs
}

func mergeAttributes(sets ...map[string]schema.Attribute) map[string]schema.Attribute {
	out := map[string]schema.Attribute{}
	for _, s := range sets {
		for k, v := range s {
			out[k] = v
		}
	}
	return out
}
