# Test only: what the soarca-full role may do on top of soarca.hcl.
path "kv/metadata/soarca/*" { capabilities = ["delete"] }
path "kv/delete/soarca/*"   { capabilities = ["update"] }
path "kv/undelete/soarca/*" { capabilities = ["update"] }
path "kv/destroy/soarca/*"  { capabilities = ["update"] }