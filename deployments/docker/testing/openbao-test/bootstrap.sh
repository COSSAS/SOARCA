#!/bin/sh
# Configures the OpenBao test server for SOARCA. Runs in the bootstrap service
# of docker-compose.yml. Every step can be repeated. Test values only.
set -eu

# create_role NAME POLICIES SECRET_ID_FILE
create_role() {
  # Deleting the role also removes its secret id, which can't be registered twice.
  bao delete "auth/approle/role/$1"
  # Short-lived tokens, so renewal and a new login can be tested in minutes.
  bao write "auth/approle/role/$1" token_policies="$2" token_ttl=1m token_max_ttl=5m
  bao write "auth/approle/role/$1/role-id" role_id="$1-test-role"
  bao write "auth/approle/role/$1/custom-secret-id" secret_id="$(cat "$3")"
}

# The development server has KV v2 at secret/; SOARCA uses kv/, as in production.
bao secrets list | grep -q '^kv/' || bao secrets enable -path=kv -version=2 kv
bao auth list | grep -q '^approle/' || bao auth enable approle

bao policy write soarca policies/soarca.hcl
bao policy write soarca-full policies/soarca-full.hcl

create_role soarca soarca test-secret-id
create_role soarca-full soarca,soarca-full test-secret-id-full
