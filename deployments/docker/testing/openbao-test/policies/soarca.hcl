# What SOARCA needs in production: list, read, create and update secrets, and
# change their description. No delete, undelete or destroy.
path "kv/data/soarca/*"              { capabilities = ["create", "update", "read"] }
path "kv/metadata/soarca/*"          { capabilities = ["list", "read", "patch"] }
path "kv/detailed-metadata/soarca/*" { capabilities = ["list"] }