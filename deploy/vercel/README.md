# Demo deployment: Vercel + Supabase

A hosted, click-through copy of the prototype. It is a demo, not production:
fictional seed data, simulated anchoring, documents stored in Postgres.

## Shape

| Piece | Where | Notes |
|---|---|---|
| `cmd/api` (portal + JSON API) | Vercel, Go framework preset, region `bom1` | Vercel runs the binary as a function and sets `PORT`. |
| Postgres | Supabase, `ap-south-1` (Mumbai), free tier | Reached through the Supavisor **transaction** pooler (port 6543). |
| Documents | `blobstore.object` in the same Postgres (`BLOB_BACKEND=postgres`) | Same AES-256-GCM envelope as the file store. Vercel has no durable disk. |
| Anchoring | `ANCHOR_BACKEND=simulated`, run by Vercel Cron at `/internal/cron/anchor` | No Fabric network on Vercel. Hobby crons run once a day, so new ledger entries show "pending" until the next run. |
| Orphan sweep | Vercel Cron at `/internal/cron/sweep` | |

## Environment (Vercel project settings, never the repo)

| Variable | Value |
|---|---|
| `DATABASE_URL` | `postgres://registry_svc.<project-ref>:<password>@<pooler-host>:6543/postgres?sslmode=require&default_query_exec_mode=exec&pool_max_conns=4` |
| `APP_ENV` | `demo` (`production` refuses `ANCHOR_BACKEND=simulated` by design) |
| `RUN_MIGRATIONS` | `false`: the service role cannot alter schema; migrate as the owner |
| `BLOB_BACKEND` | `postgres` |
| `BLOB_MASTER_KEY`, `BLOB_MASTER_KEY_ID` | 32 random bytes, base64; an id such as `demo-1` |
| `ANCHOR_BACKEND` | `simulated` |
| `ANCHOR_MAX_WAIT` | `1s` (each cron run anchors everything pending) |
| `SECURE_COOKIES` | `true` |
| `TRUSTED_PROXY_HOPS` | `1` (Vercel's edge sets `X-Forwarded-For`) |
| `CRON_SECRET` | 32+ random characters. Vercel Cron sends it as a bearer token; without it the cron routes do not exist. |

Why these settings:

* **`default_query_exec_mode=exec`**: a transaction-mode pooler hands each
  transaction a different server connection, so pgx's default named prepared
  statements break. `exec` sends each query as an unnamed statement with
  parameter types taken from the Go values. The test suite runs green in this
  mode (`TEST_DATABASE_URL=...&default_query_exec_mode=exec`).
* **`pool_max_conns=4`**: every warm function instance holds its own pool; the
  pooler multiplexes them onto Postgres.
* **`registry_svc`** is a login role in `registry_app` (migration 00008): it
  cannot alter schema or write the ledger except through `ledger.append()`.

## Database roles

Migrations run as `postgres` (Supabase MCP `apply_migration`, or goose with
the owner URL). Then, once:

```sql
CREATE ROLE registry_svc LOGIN PASSWORD '<random>' IN ROLE registry_app;
```

## Seeding

`cmd/seed` cannot run on Vercel, so the API can seed itself once:

1. Set `DEMO_SEED_ENDPOINT=true` (refused when `APP_ENV=production`) and redeploy.
2. `curl -X POST -H "Authorization: Bearer $CRON_SECRET" https://<host>/internal/seed-demo`
   returns `{"seeded":true}`; a second call returns `false`.
3. Remove `DEMO_SEED_ENDPOINT` and redeploy.

Seeding through the service encrypts documents with the deployed
`BLOB_MASTER_KEY` and writes as the least-privilege role.

## Known limits of the demo

* Vercel caps request bodies at 4.5 MB, so uploads above that fail even though
  `MAX_UPLOAD_BYTES` allows 20 MB. Production needs direct-to-storage uploads
  (presigned URLs) anyway.
* Postgres is not where documents should live at volume: move to S3-compatible
  storage behind `blob.Store` before real customers.
* Anchoring runs once a day on the Hobby plan; run `cmd/worker` on a
  long-lived host for near-real-time anchoring.
