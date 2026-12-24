# OpenBao test setup

A local [OpenBao](https://openbao.org/) that comes up configured for SOARCA, for testing the secret backend. It runs OpenBao's development server with fixed test credentials and listens on 127.0.0.1 only, so never run it anywhere else.

## Start

```bash
cd deployments/docker/testing/openbao-test
docker compose run --rm bootstrap    # starts OpenBao and configures it for SOARCA
```

The command returns 0 once OpenBao is ready. If it fails, its output shows the step that went wrong.

SOARCA itself can't use OpenBao yet; that comes with [#449](https://github.com/COSSAS/SOARCA/issues/449).

## Check

Log in with the `soarca` role and ask what its token may do:

```bash
docker compose exec openbao sh -c '
  export BAO_TOKEN=$(bao write -field=token auth/approle/login role_id=soarca-test-role secret_id=soarca-test-secret)
  for path in data metadata detailed-metadata delete undelete destroy; do
    echo "$path: $(bao token capabilities kv/$path/soarca/example)"
  done'
```

```
data: create, read, update
metadata: list, patch, read
detailed-metadata: list
delete: deny
undelete: deny
destroy: deny
```

With `soarca-full-test-role` and `soarca-full-test-secret`, `metadata` also has `delete`, and the last three show `update`.

## What's created

| Role | Role id | Secret id | Policies |
|---|---|---|---|
| `soarca` | `soarca-test-role` | `soarca-test-secret`, in `test-secret-id` | `soarca`: the least SOARCA needs, without any delete |
| `soarca-full` | `soarca-full-test-role` | `soarca-full-test-secret`, in `test-secret-id-full` | `soarca` and `soarca-full`, which adds delete, undelete and destroy |

- SOARCA's secrets go in a KV v2 engine at `kv/`, under `kv/soarca/`. The development server's own engine at `secret/` is not used.
- Tokens last one minute and can be renewed up to five, so renewal and a new login can be tested quickly.
- The OpenBao UI is at http://localhost:8200/ui/, token `soarca-test-root`.

## Things to know

- **A restart wipes everything.** OpenBao keeps its data in memory. Run `docker compose up -d` again to configure it after a restart.
- **Changing a policy or role.** Edit the file and run `docker compose up -d`. The bootstrap can be repeated and leaves stored secrets alone.
- **Another registry.** Set `OPENBAO_IMAGE` in a `.env` file next to `docker-compose.yml`, for example to `ghcr.io/openbao/openbao`.
- **A restart wipes everything.** OpenBao keeps its data in memory. Run `docker compose run --rm bootstrap` again to configure it after a restart.
- **Changing a policy or role.** Edit the file and run `docker compose run --rm bootstrap`. The bootstrap can be repeated and leaves stored secrets alone.