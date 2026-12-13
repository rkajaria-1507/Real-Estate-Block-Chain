# Demo deployment: Vercel + Supabase

A hosted, click-through copy of the prototype. It is a demo, not production:
fictional seed data, simulated anchoring, documents stored in Postgres.

## Shape

| Piece | Where | Notes |
|---|---|---|
| `cmd/api` (portal + JSON API) | Vercel, Go framework preset, region `bom1` | Vercel runs the binary as a function and sets `PORT`. |
| Postgres | Supabase, `ap-south-1` (Mumbai), free tier | Reached through the Supavisor **transaction** pooler (port 6543). |
| Documents | `blobstore.object` in the same Postgres (`BLOB_BACKEND=postgres`) | Same AES-256-GCM envelope as the file store. Vercel has no durable disk. |
| Anchoring | `/internal/cron/anchor`, called every 10 minutes by Supabase pg_cron ([`deploy/supabase/cron.sql`](../supabase/cron.sql)), daily by Vercel Cron as a fallback | The demo uses `ANCHOR_WITNESSES=simulated`; preview and production use `rfc3161,evm` (see [Anchoring](#anchoring)). |
| Orphan sweep | Vercel Cron at `/internal/cron/sweep` | |

## Environment (Vercel project settings, never the repo)

| Variable | Value |
|---|---|
| `DATABASE_URL` | `postgres://registry_svc.<project-ref>:<password>@<pooler-host>:6543/postgres?sslmode=require&default_query_exec_mode=exec&pool_max_conns=4` |
| `APP_ENV` | `demo` (`production` refuses `ANCHOR_WITNESSES=simulated` by design) |
| `MIGRATION_DATABASE_URL` | `postgres://postgres.<project-ref>@<pooler-host>:5432/postgres?sslmode=require` (session mode: goose holds an advisory lock for the run) |
| `MIGRATION_DATABASE_PASSWORD` | the Supabase database password, kept out of the URL so it needs no percent-encoding |
| `MIGRATION_BASELINE` | `2` only if 00001 and 00002 were applied outside goose (as on the first demo project); otherwise leave unset |
| `PROVISION_APP_ROLE` | `true`: create or re-password the `DATABASE_URL` role as a member of `registry_app` |
| `DEMO_AUTO_SEED` | `true`: load the fictional demo data on start-up if the database is empty (refused in production) |
| `BLOB_BACKEND` | `postgres` |
| `BLOB_MASTER_KEY`, `BLOB_MASTER_KEY_ID` | 32 random bytes, base64; an id such as `demo-1` |
| `ANCHOR_WITNESSES` | `simulated` (demo); see [Anchoring](#anchoring) for preview and production |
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
* Without the Supabase scheduler, anchoring runs once a day on the Hobby
  plan; run `deploy/supabase/cron.sql` or `cmd/worker` on a long-lived host.

## Anchoring

Every run signs a checkpoint over the new ledger entries and has each witness
stamp its hash (ADR 0012, [anchoring spec](../../docs/research/anchoring-spec.md)).
`APP_ENV=production` refuses to start with anything less than the production
column. Secrets go in Vercel's encrypted environment variables, scoped to the
one environment that needs them.

| Variable | Preview (Base Sepolia) | Production | Meaning |
|---|---|---|---|
| `ANCHOR_WITNESSES` | `rfc3161,evm` | `rfc3161,evm` (required) | Comma list of `rfc3161`, `evm`, `fabric`, `simulated`, or `none`. `simulated` is refused in production. Replaces `ANCHOR_BACKEND`, still read when this is unset. |
| `LEDGER_LOG_ID` | default `wb-records/preview` | default `wb-records/prod` | Named in every checkpoint. Never change it on a live ledger. |
| `CHECKPOINT_KMS_KEY_ID` | optional | required | KMS key (ECC_NIST_P256, SIGN_VERIFY) that signs checkpoints. |
| `CHECKPOINT_SIGNING_KEY` | optional: a P-256 private key, PEM or base64 DER | refused | Interim env key. Unset everywhere: an ephemeral key per process (a warning is logged; each restart publishes a new key). |
| `CHECKPOINT_KEY_ID` | optional | optional | Published key id, e.g. `ck-2026-12`. Default `ck-` + 16 hex of SHA-256(SPKI). |
| `AWS_REGION` | `ap-south-1` | `ap-south-1` | KMS region. |
| `AWS_ROLE_ARN` | the anchoring role | the anchoring role | Assumed with the Vercel OIDC token (`x-vercel-oidc-token` on the cron request, or `VERCEL_OIDC_TOKEN`). No static AWS keys. |
| `TSA_URL` | default `https://freetsa.org/tsr` | required: the CCA-licensed TSA | RFC 3161 endpoint. |
| `TSA_CA_CERTS` | optional: the FreeTSA root, so the chain is checked | required | PEM root(s) the TSA must chain to; `\n` escapes are accepted. |
| `EVM_RPC_URL` | Base Sepolia RPC | Base mainnet RPC | May embed a provider API key: it is redacted from every log and error. |
| `EVM_CHAIN_ID` | default `84532` | must be `8453` (default) | |
| `EVM_CONTRACT` | Sepolia `CheckpointAnchor` address | mainnet address | See [contracts/README.md](../../contracts/README.md). |
| `EVM_KMS_KEY_ID` | optional | required | KMS key (ECC_SECG_P256K1) of the submitter. |
| `EVM_PRIVATE_KEY` | allowed: hex secp256k1 key of a Sepolia-only wallet | refused (testnets only) | |
| `EVM_START_BLOCK` | contract deployment block | contract deployment block | Where log searches start when adopting an earlier anchor. |
| `EVM_CONFIRMATIONS` | `10` | `10` or more | Blocks on top of the receipt before a witness is confirmed. |
| `EVM_MAX_FEE_GWEI` | `50` | `50` | Fee cap, also for stuck-transaction replacements (+25% each). |
| `EVM_REPLACE_AFTER` | `3m` | `3m` | Replace a pending transaction (same nonce) after this long. |
| `ANCHOR_CRON_BUDGET` | `50s` | `50s` | Work per cron call (max `5m`; Vercel's function limit applies). |
| `ANCHOR_ALERT_AFTER` | `1h` | `1h` | Error log with `alert=true` when the oldest entry stays unwitnessed this long. |
| `CRON_SECRET` | 32+ random characters | 32+ random characters | Bearer token of every `/internal/cron/*` call. |

Alerts are error-level JSON logs with `"alert":true`; route them from a
Vercel log drain. They fire when entries stay unwitnessed past
`ANCHOR_ALERT_AFTER`, on a witness conflict (`ErrConflict`, which pages), when a
witness fails for good (status `failed`: an operator sets it back to `pending`
after fixing the cause), and when the ledger or a checkpoint does not verify.

AWS side (once per account): an IAM OIDC provider for
`https://oidc.vercel.com/<team-slug>`, audience `https://vercel.com/<team-slug>`;
a role whose trust policy limits `sub` to this project and environment;
permissions `kms:Sign` and `kms:GetPublicKey` on the two keys only.

The public keys are served at `/.well-known/ledger-keys.json` and listed in
[docs/ledger-keys.md](../../docs/ledger-keys.md).
