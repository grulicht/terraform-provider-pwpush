terraform {
  required_version = ">= 1.11"
  required_providers {
    pwpush = {
      source = "grulicht/pwpush"
    }
  }
}

# The e2e workflows start Password Pusher with docker/acc and set
# PWPUSH_TOKEN; the endpoint is the local instance.
provider "pwpush" {
  endpoint = "http://localhost:5100"
}
