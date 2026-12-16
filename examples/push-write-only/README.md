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
| <a name="input_name"></a> [name](#input\_name) | Name of the push | `string` | `"Generated credentials"` | no |
| <a name="input_password_length"></a> [password\_length](#input\_password\_length) | Length of a generated password | `number` | `24` | no |
| <a name="input_password_type"></a> [password\_type](#input\_password\_type) | Type of the generated secret: password, passphrase or pin | `string` | `"password"` | no |
| <a name="input_payload_version"></a> [payload\_version](#input\_payload\_version) | Change to push a newly generated secret | `number` | `1` | no |

## Outputs

| Name | Description |
| ---- | ----------- |
| <a name="output_push_url"></a> [push\_url](#output\_push\_url) | n/a |
<!-- END_TF_DOCS -->