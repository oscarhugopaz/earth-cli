# run-watches

The hosted executor for resolved plans. It claims due watches from the user's
Supabase project, executes each metric plan against the Copernicus Statistical
API, and upserts the normalized series. No laptop, no GitHub Actions.

## Deploy

Run from the `watch/` directory:

```console
$ cd watch
$ supabase functions deploy run-watches
$ supabase secrets set \
    CDSE_CLIENT_ID=... \
    CDSE_CLIENT_SECRET=... \
    EARTHWATCH_RUNNER_SECRET=...
```

If your CLI version ignores `supabase/config.toml`, deploy with
`--no-verify-jwt`; the function still requires the runner secret.

`SUPABASE_URL` and `SUPABASE_SERVICE_ROLE_KEY` are provided by the Edge
Function runtime. Never expose the service role key to the viewer or the CLI.

## Invoke

The runner is server-to-server. `supabase/config.toml` sets `verify_jwt = false`
so the cron can authenticate with a custom secret instead of storing the
service role JWT in a cron job. The function requires either:

- `x-earthwatch-secret: <EARTHWATCH_RUNNER_SECRET>`, or
- `Authorization: Bearer <SUPABASE_SERVICE_ROLE_KEY>` when the custom secret is
  not configured.

A workspace owner can also trigger one watch with their Supabase JWT. The
function verifies the session and workspace ownership before executing:

```console
$ curl -X POST "https://<project>.supabase.co/functions/v1/run-watches" \
    -H "Authorization: Bearer $USER_ACCESS_TOKEN" \
    -H "apikey: $SUPABASE_ANON_KEY" \
    -H "content-type: application/json" \
    -d '{"mode":"run-watch","slug":"vineyard"}'
```

`earth watch run <slug>` uses this path. It never exposes the runner secret or
service role key.

Set `EARTHWATCH_RUNNER_SECRET` in production. If you prefer JWT verification,
flip `verify_jwt` to `true` and send the service role token from the cron.

Run mode (default) claims and executes up to three watches:

```console
$ curl -X POST "https://<project>.supabase.co/functions/v1/run-watches" \
    -H "x-earthwatch-secret: $EARTHWATCH_RUNNER_SECRET" \
    -H "content-type: application/json" \
    -d '{"mode":"run","batch_size":3}'
```

Maintenance mode expires and purges old watches without claiming work:

```console
$ curl -X POST "https://<project>.supabase.co/functions/v1/run-watches" \
    -H "x-earthwatch-secret: $EARTHWATCH_RUNNER_SECRET" \
    -H "content-type: application/json" \
    -d '{"mode":"maintenance"}'
```

## Webhooks and alerts

A watch can declare a webhook and a change threshold in `earth.yaml`:

```yaml
spec:
  webhook: https://hooks.example.com/earthwatch
  alert:
    change_percent: 15
```

After each run the function posts a JSON payload with the status, metric
summaries, latest and previous means, the percentage change, and an `alert`
flag. The event is `watch.alert` when any metric crosses the threshold and
`watch.run` otherwise.

When `EARTHWATCH_WEBHOOK_SECRET` is set, requests include:

```text
X-Earthwatch-Signature: sha256=<hex HMAC-SHA256 of the raw body>
X-Earthwatch-Event: watch.run | watch.alert
```

Verify the signature against the raw request body before trusting the payload.
Deliveries retry three times with backoff. Non-HTTPS URLs, localhost, and
private IP ranges are rejected by the runner.

## Response

```json
{
  "mode": "run",
  "claimed": 1,
  "expired": 0,
  "results": [
    {
      "watch": "vineyard",
      "status": "ok",
      "metrics": 2,
      "intervals": 18
    }
  ]
}
```

`status` is `ok`, `partial`, `error`, or `skipped`. Per-metric failures do not
abort the other metrics. The watch's `last_error` is updated with a concise
summary.

## Scheduling

Phase 3 (`earth watch init`) creates the cron schedule. The manual path is a
`pg_cron` job with `pg_net`, for example every five minutes:

```sql
select cron.schedule(
  'earthwatch-run',
  '*/5 * * * *',
  $$
  select net.http_post(
    url := 'https://<project>.supabase.co/functions/v1/run-watches',
    headers := jsonb_build_object(
      'content-type', 'application/json',
      'x-earthwatch-secret', '<runner-secret>'
    ),
    body := '{"mode":"run","batch_size":3}'::jsonb
  );
  $$
);
```

Keep the runner secret in Supabase Vault for production. The example is inline
for readability only.

A daily maintenance job can call `earthwatch_expire_watches()` and
`earthwatch_purge_expired_watches()` directly from SQL, or invoke the function
with `{"mode":"maintenance"}`.

## Limits

- Default batch: 3 watches; maximum: 5. The free Edge Function wall clock is
  150 seconds. Raise the batch only if the function completes comfortably.
- Metrics run sequentially per watch to stay friendly to the CDSE rate limits.
- The runner never stores raw credentials or plans from another user's project.

## Tests

The pure helpers are tested without the Edge runtime:

From the `watch/` directory:

```console
$ deno test supabase/functions/run-watches/lib_test.ts
```

CI runs `deno check`, `deno test`, and `deno lint` in the `watch` job.
