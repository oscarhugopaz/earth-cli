# Supabase blueprint

This folder is the backend that Earthwatch applies to **your** Supabase project.
There is no central database. The CLI will wrap these steps in Phase 3
(`earth watch init`); the manual path always works.

Use a dedicated Supabase project (or review collisions first): the blueprint
owns the `public` schema and uses generic table names such as `watches` and
`profiles`. Function names are prefixed with `earthwatch_` to reduce collisions.

## Apply manually

Requirements: the [Supabase CLI](https://supabase.com/docs/guides/cli) and a
Supabase project. Run the commands from the `watch/` directory so the CLI finds
`supabase/`.

```console
$ cd watch
$ supabase link --project-ref <project-ref>
$ supabase db push
```

The migration creates:

- `profiles`, `workspaces`, `watches`, `watch_metrics`, `watch_runs`,
  `watch_series`;
- RLS policies: owner writes, public reads, unlisted via share token;
- quotas: 10 active watches per workspace, 3 metrics per watch, 90-day TTL;
- `earthwatch_expire_watches()` and `earthwatch_purge_expired_watches()`;
- `earthwatch_claim_due_watches()` for the Edge Function;
- `earthwatch_get_watch_by_share_token()` for unlisted viewer links;
- a profile bootstrap trigger on `auth.users`.

## Edge Function

The Phase 2 runner lives in [`functions/run-watches/`](functions/run-watches/).
It claims due watches, executes their resolved plans against the Copernicus
Statistical API, and writes `watch_runs` and `watch_series`.

Manual deploy:

```console
$ cd watch
$ supabase functions deploy run-watches
$ supabase secrets set \
    CDSE_CLIENT_ID=... \
    CDSE_CLIENT_SECRET=... \
    EARTHWATCH_RUNNER_SECRET=...
```

See [`functions/run-watches/README.md`](functions/run-watches/README.md) for the
invoke contract, maintenance mode, cron SQL, and the Deno tests. The CDSE
request/response path was validated live; the Supabase write path is verified
end-to-end in Phase 3.

## What `earth watch init` will add

- apply this migration;
- deploy `run-watches`;
- set the CDSE and runner secrets;
- create the pg_cron schedules;
- verify the project and print the function URL.

`earth watch apply` (Phase 4) then writes the workspace, watch, metrics, and
resolved plans with the user's JWT. The viewer (Phase 5) reads the project with
the anon key and RLS, or through `earthwatch_get_watch_by_share_token` for
unlisted links.

## Secrets

The plan contains no secrets. The Edge Function uses:

- `CDSE_CLIENT_ID`
- `CDSE_CLIENT_SECRET`
- `EARTHWATCH_RUNNER_SECRET` (recommended; sent as `x-earthwatch-secret`)

Set them from `watch/` with:

```console
$ supabase secrets set \
    CDSE_CLIENT_ID=... \
    CDSE_CLIENT_SECRET=... \
    EARTHWATCH_RUNNER_SECRET=...
```

Never put the service role key in the viewer or the CLI. The service role is
only for the Edge Function and trusted server-side jobs.

## Local development

If you have Docker:

From `watch/`:

```console
$ supabase start
$ supabase db reset
```

The migration is in `migrations/20261210000100_init.sql`. The resolved-plan
contract is in [`../plan.md`](../plan.md).
