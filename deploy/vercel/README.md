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
| `MIGRATION_DATABASE_URL` | `postgres://postgres.<project-ref>@<pooler-host>:5432/postgres?sslmode=require` (session mode: goose holds an advisory lock for the run) |
| `MIGRATION_DATABASE_PASSWORD` | the Supabase database password, kept out of the URL so it needs no percent-encoding |
| `MIGRATION_BASELINE` | `2` only if 00001 and 00002 were applied outside goose (as on the first demo project); otherwise leave unset |
| `PROVISION_APP_ROLE` | `true`: create or re-password the `DATABASE_URL` role as a member of `registry_app` |
| `DEMO_AUTO_SEED` | `true`: load the fictional demo data on start-up if the database is empty (refused in production) |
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

## Start-up sequence

Each cold start, in order:

1. Opens a short-lived pool on `MIGRATION_DATABASE_URL` (the owner role),
   applies `MIGRATION_BASELINE` if goose has no history yet, runs goose, and
   creates or re-passwords the serving role from `DATABASE_URL`. That pool is
   then closed: the serving process never keeps owner credentials open.
2. Opens the serving pool on `DATABASE_URL` (least privilege).
3. With `DEMO_AUTO_SEED=true`, seeds through the serving role, so documents
   are encrypted with the deployed `BLOB_MASTER_KEY`. It is a no-op once
   seeded; a concurrent cold start that loses the race logs and carries on.

Multi-host URLs (`host1:6543,host2:6543`) are accepted: pgx tries each host in
turn, which covers Supabase's `aws-0`/`aws-1` pooler prefixes.

For a real deployment, run migrations from CI with the owner URL instead,
and leave `MIGRATION_DATABASE_URL` unset on the service, so a compromised
function holds no DDL rights. Cold starts also get cheaper.

## Known limits of the demo

* Vercel caps request bodies at 4.5 MB, so uploads above that fail even though
  `MAX_UPLOAD_BYTES` allows 20 MB. Production needs direct-to-storage uploads
  (presigned URLs) anyway.
* Postgres is not where documents should live at volume: move to S3-compatible
  storage behind `blob.Store` before real customers.
* Anchoring runs once a day on the Hobby plan; run `cmd/worker` on a
  long-lived host for near-real-time anchoring.
