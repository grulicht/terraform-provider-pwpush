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
| [pwpush_push.example](https://registry.terraform.io/providers/grulicht/pwpush/latest/docs/resources/push) | resource |

## Inputs

| Name | Description | Type | Default | Required |
| ---- | ----------- | ---- | ------- | :------: |
| <a name="input_url_note"></a> [url\_note](#input\_url\_note) | Optional note for the URL push | `string` | `"URL-based push example"` | no |
| <a name="input_url_payload"></a> [url\_payload](#input\_url\_payload) | The URL to be pushed | `string` | n/a | yes |

## Outputs

| Name | Description |
| ---- | ----------- |
| <a name="output_push_url"></a> [push\_url](#output\_push\_url) | n/a |
<!-- END_TF_DOCS -->