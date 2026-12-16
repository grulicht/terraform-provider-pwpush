package internal

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// NewProviderServer serves the provider over protocol 5, which every
// Terraform and OpenTofu version that ran the SDKv2 provider (v0.1.2 and
// earlier) speaks.
func NewProviderServer(_ context.Context) (tfprotov5.ProviderServer, error) {
	return providerserver.NewProtocol5(NewFrameworkProvider())(), nil
}
