#!/usr/bin/env bash
# Creates the user of the acceptance tests in the Password Pusher container of
# docker/acc and prints a new API token (the instance keeps only a digest of
# the token, so every run issues a new one).
set -euo pipefail

project=${1:-pwpush-acc}
container=$(docker compose -p "$project" -f docker/acc/docker-compose.yml ps -q pwpush)

docker exec "$container" sh -c 'cd /opt/PasswordPusher && RAILS_ENV=production bin/rails runner "
u = User.find_or_initialize_by(email: %q(acc@example.com))
if u.new_record?
  u.password = %q(Acc-Passw0rd-Terraform)
  u.confirmed_at = Time.now
  u.save!
end
u.regenerate_authentication_token!
puts %q(ACC_TOKEN=) + u.authentication_token
"' 2>/dev/null | sed -n 's/^ACC_TOKEN=//p'
