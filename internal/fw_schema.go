package internal

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Schema building blocks shared by the resources. They keep the attribute
// kinds of v0.1.2 (SDKv2). An optional argument with a default is
// optional+computed with a compatDefault plan modifier: SDKv2 stored an unset
// argument as null or as its zero value depending on the resource, and both
// must plan no change.

// optionalString is an optional string stored as "" when unset, as v0.1.2 did.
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

// compatDefault plans the default of an argument the configuration leaves
// out, except that an existing resource keeps a null or default value it
// already has: state written by v0.1.2 holds either.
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

// stableString is a computed string that keeps its value across plans.
func stableString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}
