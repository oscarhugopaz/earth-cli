# Edge Functions

Phase 2 adds `run-watches`, the hosted executor for resolved plans.

Planned behavior:

1. Call `claim_due_watches(10)` with the service role.
2. For each claimed watch, read its metrics and plans.
3. Get a CDSE OAuth token with `CDSE_CLIENT_ID` / `CDSE_CLIENT_SECRET`.
4. Post the evalscript and input to the Copernicus Statistical API.
5. Upsert `watch_series`, write `watch_runs`, and set `next_run_at`.
6. Expire and purge through the SQL functions.

The function does not know about observation names or spectral indices. The CLI
already resolved those into the plan (see [`../../plan.md`](../../plan.md)).
