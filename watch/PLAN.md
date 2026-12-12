# Earthwatch plan

Earthwatch is part of `earth-cli` under [`watch/`](.). It is open-source
infrastructure: an installable CLI plus a Supabase blueprint. Each user runs it
against their own Supabase project and deploys the viewer to their own hosting.
There is no central Earthwatch database or account.

This file is the source of truth for the phases. Only one phase is in progress
at a time.

## Repository split

- `earth-cli/watch` — implementation, Supabase blueprint, Edge Function, specs,
  examples, and docs.
- `oscarhugopaz/earthwatch` — landing page and demo viewer only. No code moves
  back there.

## Phase 0 — Foundation · done

- [x] Public repository and landing page.
- [x] `earth.yaml` spec and JSON Schema.
- [x] Static single-watch viewer with real Copernicus data.
- [x] Local runner (`earth watch run`) using the Earth engine.
- [x] CI for Go, SQL, plan schema, and Deno.
- [x] Landing and demo viewer kept in the separate `earthwatch` repo.

## Migration into earth-cli · done

The functional tree now lives in `earth-cli/watch/`. The landing and demo remain
in `oscarhugopaz/earthwatch`; `earth` does not deploy GitHub Pages.

- [x] Move spec, Supabase blueprint, Edge Function, schemas, examples, plan.
- [x] Port the spec parser and add local `earth watch run/validate`.
- [x] Embed the blueprint with `go:embed`.
- [x] Add SQL/plan/Deno checks to the earth-cli CI.
- [x] Keep the landing and demo out of this repository.

## Phase 1 — Supabase blueprint · done (code)

The schema and contract that `earth watch init` will apply to a user's project.

- [x] Tables: `profiles`, `workspaces`, `watches`, `watch_metrics`,
      `watch_runs`, `watch_series`.
- [x] Row-level security: owner writes, public reads, unlisted via share token.
- [x] Quotas: max active watches per workspace, max metrics per watch, max TTL.
- [x] Lifecycle functions: `earthwatch_expire_watches`, `earthwatch_purge_expired_watches`.
- [x] Runner claim function: `earthwatch_claim_due_watches` for the Edge Function.
- [x] Share-token RPC: `earthwatch_get_watch_by_share_token`.
- [x] Resolved-plan contract (`plan.md` + `schema/plan.schema.json`).
- [x] Manual apply instructions in `supabase/README.md`.

**Done when:** the migration parses as PostgreSQL, the RLS policies are
reviewable, and the plan schema validates the NDVI example. Live apply is
verified in Phase 3.

## Phase 2 — Edge Function executor · done (code + CDSE live)

- [x] `run-watches` Edge Function: claim due watches, read metric plans.
- [x] CDSE OAuth client credentials, cached per invocation.
- [x] Statistical API request from the resolved plan (validated live).
- [x] Normalize intervals into `watch_series`; record `watch_runs`.
- [x] Update `next_run_at` / `last_error`; partial results stay honest.
- [x] Cron schedule (pg_cron + pg_net), created by `earth watch init`.
- [x] Fixture test for plan → request → normalized series.

**Done when:** the CDSE request/response path is validated live, the helper
tests pass, and the function type-checks. The Supabase write path is verified
end-to-end in Phase 3.

## Phase 3 — `earth watch init` · done (live re-run)

- [x] `earth watch init --supabase <project-ref>`.
- [x] Apply migrations with the Supabase CLI or the Management API.
- [x] Deploy the Edge Function and set CDSE secrets.
- [x] Create the cron schedule.
- [x] `--print` and `--dry-run` show every SQL statement and command.
- [x] Idempotent re-runs.

**Done when:** a new user can point the CLI at a fresh Supabase project and get
the complete backend without opening the dashboard. The schema migration was
validated manually and the idempotent init/deploy/secrets/cron path was validated
live; a fresh-project init run is the final verification.

## Phase 4 — `earth watch apply` · done (live)

- [x] Resolve an observation into a portable plan (collection, evalscript,
      output id, unit, formula, resolution, interval, percentiles).
- [x] `earth watch plan` to inspect the plans and PU estimate without writes.
- [x] Create or update workspace, watch, and metrics with the user's JWT.
- [x] Compute `expires_at` from the TTL and schedule the first run.
- [x] Local `earth watch run` and `earth watch validate`.
- [x] Hosted `earth watch get/list/delete/run`.
- [x] Magic-link login with a local 0600 session and refresh.
- [x] JSON output everywhere.

**Done when:** `earth watch apply -f earth.yaml` creates a watch that the
Edge Function can execute. Validated live: apply, cron execution, manual run,
list, get, delete, and idempotent re-apply.

## Phase 5 — Viewer + deploy · done (static)

- [x] Static viewer template reading the user's Supabase.
- [x] Three layouts: single watch, portfolio, embed.
- [x] Share tokens for unlisted watches; public reads via RLS.
- [x] Unlisted watches read through `earthwatch_get_watch_by_share_token`.
- [x] `earth watch viewer deploy` builds a self-contained `index.html`.
- [x] `earth watch viewer deploy --target plak` publishes through Plak CLI
      static sites (`plak add --static` + `plak push` to the attached remote).
- [x] `earth watch viewer serve` previews it locally.
- [x] `earth watch viewer open` prints the public URL or local build.
- [x] `earth watch workspace update --viewer-url` points share links at the user's host.
- [x] The viewer is a static build; the user owns the deployment.

Supabase Storage serves HTML as `text/plain` by design, so one-click hosting on
`*.supabase.co` is not possible. The CLI exports the static file for Vercel,
Netlify, GitHub Pages, Cloudflare Pages, S3, or any web server.

**Done when:** the CLI produces a working viewer for the user's hosting and the
workspace can point at its public URL.

## Phase 6 — Workspaces and sharing · done

- [x] Handles, themes, and display names.
- [x] Custom domains on the user's viewer (stored as workspace metadata).
- [x] Share-link rotation and revocation.
- [x] Quota and processing-unit visibility in the CLI.
- [x] Realtime publication for `watch_series` (the static viewer polls).

**Done when:** one user can run multiple watches under one branded workspace
without any central account.

## Phase 7 — Release · done (fresh-project caveat above)

- [x] End-to-end from an empty schema: drop all Earthwatch objects, apply both
      migrations, create a fresh auth user, apply, run, view, share, usage, delete.
      Creating a separate disposable Supabase project was blocked by the
      available token (`403 Forbidden` on `projects create`).
- [x] Schema versioning with `public.earthwatch_migrations` and viewer
      `viewerVersion`.
- [x] Release binaries and Homebrew formula (v0.6.1 line).
- [x] Docs: install, init, apply, viewer deploy, destroy.
- [x] Update the separate `earthwatch` landing/demo with the shipped commands
      (Supabase and Plak references, `--target plak` viewer deploy).

**Done when:** a new user can go from `install` to a live watch by following the
README, with no private infrastructure involved.

## Phase 8 — Events · done

- [x] `spec.webhook` with HMAC-SHA256 signatures.
- [x] Webhook URLs isolated in owner-only `watch_hooks` (never public metadata).
- [x] Delivery retries and private-host rejection.
- [x] `spec.alert.change_percent` computed from the latest two intervals.
- [x] Payload includes metric summaries, latest/previous means, and change.
- [x] Init generates and stores `EARTHWATCH_WEBHOOK_SECRET`.
