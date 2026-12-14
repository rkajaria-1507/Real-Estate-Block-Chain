-- Supabase scheduler for the anchoring cron (ADR 0012).
--
-- Not a goose migration: it names the deployment URL and reads a Vault
-- secret, both per environment. Run it once per Supabase project, as the
-- postgres role in the SQL editor, after the API is deployed:
--
--   1. Dashboard > Integrations: enable pg_cron and pg_net (or the two
--      CREATE EXTENSION lines below).
--   2. Store the two secrets in Vault (once; vault.update_secret to rotate):
--        select vault.create_secret('https://<api-host>', 'dalil_api_url');
--        select vault.create_secret('<the CRON_SECRET of that deployment>', 'dalil_cron_secret');
--   3. Run this file. Re-running it is safe: cron.schedule replaces a job
--      of the same name.
--
-- Every 10 minutes it POSTs /internal/cron/anchor with the CRON_SECRET as a
-- bearer token. One call builds checkpoints and drives witnesses for at
-- most ANCHOR_CRON_BUDGET (50 s); the handler keeps going if pg_net gives up
-- first, and a run that overlaps another stops at the lease. The two daily
-- Vercel crons in vercel.json stay as the fallback when this scheduler is
-- down.
--
-- The decrypted secret sits in net.http_request_queue until the request is
-- sent, so only postgres and the Supabase service roles may read schema
-- net; the API's role must not.

create extension if not exists pg_cron;
create extension if not exists pg_net;

do $$
begin
  if exists (select 1 from pg_roles where rolname = 'registry_app') then
    revoke all on schema net from registry_app;
    revoke all on all tables in schema net from registry_app;
  end if;
end
$$;

select cron.schedule(
  'dalil-anchor',
  '*/10 * * * *',
  $job$
  select net.http_post(
    url := (select decrypted_secret from vault.decrypted_secrets where name = 'dalil_api_url')
           || '/internal/cron/anchor',
    headers := jsonb_build_object(
      'Content-Type', 'application/json',
      'Authorization', 'Bearer ' || (select decrypted_secret from vault.decrypted_secrets where name = 'dalil_cron_secret')
    ),
    body := '{}'::jsonb,
    timeout_milliseconds := 55000
  );
  $job$
);

-- Nightly full integrity check (ledger, documents, checkpoints). It logs
-- an alert on any break; the response is kept in net._http_response.
select cron.schedule(
  'dalil-verify',
  '15 21 * * *', -- 02:45 IST
  $job$
  select net.http_get(
    url := (select decrypted_secret from vault.decrypted_secrets where name = 'dalil_api_url')
           || '/internal/cron/verify',
    headers := jsonb_build_object(
      'Authorization', 'Bearer ' || (select decrypted_secret from vault.decrypted_secrets where name = 'dalil_cron_secret')
    ),
    timeout_milliseconds := 55000
  );
  $job$
);

-- Check:
--   select jobname, schedule, active from cron.job where jobname like 'dalil-%';
--   select status, return_message, start_time from cron.job_run_details
--     order by start_time desc limit 10;
--   select status_code, left(content, 300), created from net._http_response
--     order by created desc limit 10;
-- Stop:
--   select cron.unschedule('dalil-anchor'); select cron.unschedule('dalil-verify');
