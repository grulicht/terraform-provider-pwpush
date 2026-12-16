package internal

import (
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// The registries of the provider (fw_provider.go serves them).

var frameworkResources = []func() resource.Resource{
	withIdentity(newPushResource),
	withIdentity(newRequestResource),
}

var frameworkDataSources = []func() datasource.DataSource{
	newVersionDataSource,
	newPushesDataSource,
	newPreviewDataSource("push"),
	newAuditDataSource("push"),
	newRequestsDataSource,
	newPreviewDataSource("request"),
	newAuditDataSource("request"),
	newWorkspacesDataSource,
}

var frameworkEphemeralResources = []func() ephemeral.EphemeralResource{
	newPasswordEphemeral,
	newPushSecretEphemeral,
	newRequestResponseEphemeral,
}

var frameworkActions = []func() action.Action{
	newPushExpireAction,
	newRequestCloseAction,
	newRequestRespondAction,
}
