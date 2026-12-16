<!-- BEGIN_TF_DOCS -->
## Requirements

| Name | Version |
| ---- | ------- |
| <a name="requirement_terraform"></a> [terraform](#requirement\_terraform) | >= 1.11 |
| <a name="requirement_pwpush"></a> [pwpush](#requirement\_pwpush) | ~> 1.0 |

## Providers

| Name | Version |
| ---- | ------- |
| <a name="provider_pwpush"></a> [pwpush](#provider\_pwpush) | ~> 1.0 |

## Resources

| Name | Type |
| ---- | ---- |
| [pwpush_request.example](https://registry.terraform.io/providers/grulicht/pwpush/latest/docs/resources/request) | resource |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| <a name="input_name"></a> [name](#input\_name) | Name of the request | `string` | `"Monitoring API key"` | no |
| <a name="input_request"></a> [request](#input\_request) | What the recipient is asked for | `string` | `"Please send the API key of your monitoring account."` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| <a name="output_request_url"></a> [request\_url](#output\_request\_url) | n/a |
<!-- END_TF_DOCS -->