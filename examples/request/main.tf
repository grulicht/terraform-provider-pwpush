terraform {
  required_version = ">= 1.11"
  required_providers {
    pwpush = {
      source  = "grulicht/pwpush"
      version = "~> 1.0"
    }
  }
}

provider "pwpush" {
  # endpoint        = "https://eu.pwpush.com" # or PWPUSH_ENDPOINT; defaults to https://pwpush.com
  # token           = "your-api-token"        # or PWPUSH_TOKEN; needed for files, refresh and import
  # skip_ssl_verify = false
}
