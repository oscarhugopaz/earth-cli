# Earthwatch

**Ephemeral Earth observation, defined as code.**

`earth watch` is part of **earth-cli**, an open-source CLI and reference stack for ephemeral Earth observation. It runs on your own Supabase project and your own hosting; there is no central account.

It turns a YAML file into a watch over a patch of Earth: an area, one or more
observations, a cadence, and a TTL. The hosted runtime uses **your own Supabase**,
with a viewer **you host yourself**. No shared database. No vendor lock-in.

The product principle: **a YAML file or one CLI command.** The CLI does the
wiring: schema, RLS, Edge Function, Cron, and viewer deployment.

```console
$ earth watch up -f earth.yaml --viewer vercel
✓ supabase ready    your-project.supabase.co
✓ watch vineyard    applied · 2 metrics
✓ viewer deployed   my-earthwatch.vercel.app
  first run queued · expires in 14d
```

**Status.** The local path is available today:

```console
$ earth watch run -f watch/examples/vineyard.yaml
```

That executes the watch once through the Earth engine and writes a JSON
snapshot. The Supabase schema, RLS, quotas, TTL, share-token RPC, resolved-plan
contract, and the `run-watches` Edge Function are in this folder. The CDSE
request/response path, a from-scratch schema reset, the hosted
init/login/apply/run/viewer/share/usage flow, and the static viewer against
live data were validated. See [PLAN.md](PLAN.md).

- Landing and demo: <https://oscarhugopaz.github.io/earthwatch/>
- Source: <https://github.com/oscarhugopaz/earth-cli/tree/main/watch>
- Spec: [`schema/earth.schema.json`](schema/earth.schema.json)

## Why

Earth observation is becoming a normal developer primitive, but the tools still
assume you want a permanent dashboard, a database, and a small infrastructure
project for every interesting place.

Most observations do not need to be permanent. A vineyard needs a watch for the
growing season. A flood response needs one for two weeks. A construction site
needs one until the project ends. Earthwatch makes the watch a small, disposable
resource: define it in YAML, apply it from the CLI, share the view, let it expire.

The important design decision: **a watch is a row, not a database.** Each user's
Supabase project holds many watches with row-level security. The CLI and the
viewer talk to that project directly. There is no API in the middle, and no
central Earthwatch database.

## Bring your own

Earthwatch is infrastructure, not a SaaS:

- **your Supabase project** — the schema, RLS, Edge Function, Cron, and data;
- **your Copernicus credentials** — the processing units are yours;
- **your hosting** — Vercel, GitHub Pages, Supabase Storage, or a static export;
- **your viewer** — a static build pointed at your Supabase URL and anon key;
- **your exit** — delete the project and everything goes with it.

The CLI is the installer and the control plane. It runs locally with your
credentials and never sends your data to a central service. `--print` and
`--dry-run` show the SQL and the commands before applying them.

## Supabase blueprint

The [`supabase/`](supabase/) folder is the backend that `earth watch init`
applies to your project:

- [`migrations/20261210000100_init.sql`](supabase/migrations/20261210000100_init.sql):
  tables, RLS, quotas, TTL, share-token RPC, and the runner claim function.
- [`plan.md`](plan.md): the portable resolved-plan contract.
- [`schema/plan.schema.json`](schema/plan.schema.json): JSON Schema for a plan.
- [`examples/plan.ndvi.json`](examples/plan.ndvi.json): a real NDVI plan.
- [`supabase/functions/run-watches/`](supabase/functions/run-watches/): the
  hosted executor, its Deno tests, and the manual invoke/cron docs.

Manual apply today:

Run from this directory so the Supabase CLI finds `supabase/`:

```console
$ cd watch
$ supabase link --project-ref <project-ref>
$ supabase db push
```

The CLI will wrap this, deploy the Edge Function, set the CDSE secrets, and
create the cron schedule. There is no central database to opt into.

## A watch

```yaml
apiVersion: earth/v1
kind: Watch
metadata:
  name: vineyard
  title: Valle de Colchagua
spec:
  area:
    bbox: [-70.8, -33.6, -70.4, -33.3]
  metrics:
    - observation: vegetation
    - observation: moisture
  window: 90d
  every: 24h
  ttl: 14d
  visibility: unlisted
```

Save the file as `earth.yaml`. The CLI accepts any path with `-f`; the
convention is `earth.yaml`.

| Field | Meaning |
| --- | --- |
| `area.bbox` | `[minLon, minLat, maxLon, maxLat]` in WGS84. |
| `metrics[]` | One to three semantic observations. Each one becomes a series. |
| `window` | Rolling history used by every run. Series upserts are idempotent. |
| `every` | Cadence. Minimum is intentionally boring: hourly, not streaming. |
| `ttl` | When the watch expires. The page becomes a tombstone, then data is purged. |
| `visibility` | `unlisted` by default. Share the link; do not publish the farm. |
| `webhook` | Optional HTTPS endpoint called after every run. |
| `alert.change_percent` | Optional threshold. The run is marked as an alert when the latest interval moves by at least this percentage. |

Webhooks are signed with `X-Earthwatch-Signature: sha256=<hmac>` using the
project's `EARTHWATCH_WEBHOOK_SECRET`. The payload includes the run status,
metric summaries, the latest and previous means, the percentage change, and an
`alert` flag. Failed deliveries retry three times; non-HTTPS and private hosts
are rejected. The endpoint and threshold live in the owner-only `watch_hooks`
table, never in data exposed by public watch reads.

```yaml
spec:
  webhook: https://hooks.example.com/earthwatch
  alert:
    change_percent: 15
```

The full list of observations is the one implemented by `earth-cli`:
`vegetation`, `flood`, `moisture`, `temperature`, `burnt-area`, `snow`,
`urban`, `crop`, `atmosphere`, `methane`, `ozone`, `carbon-monoxide`,
`sulfur-dioxide`, `aerosol`, `soil-moisture`, `land-cover`, `water-quality`,
`water-temperature`, and `chlorophyll`.

## Local run

Requirements: Go 1.26+ and the Copernicus credentials that `earth-cli` already
uses.

```console
$ go build -o bin/earth ./cmd/earth
$ ./bin/earth watch plan -f watch/examples/vineyard.yaml
$ ./bin/earth watch run -f watch/examples/vineyard.yaml
```

`watch plan` resolves the portable plans, evalscripts, collections, and PU
estimate without writing to Supabase. `watch run` executes the observation once
per metric, writes a snapshot to `data/<name>.json`, and prints a summary.
`--out` changes the directory and `--json` prints the snapshot to stdout. The
same snapshot shape is used by the demo viewer.

Validate a spec without touching the network:

```console
$ earth watch validate -f watch/examples/vineyard.yaml
```

## Hosted run

The hosted runtime lives in the user's own Supabase project. Prepare it once,
authenticate with a magic link, and apply the same `earth.yaml`:

```console
$ earth watch init --supabase <project-ref>
$ earth watch login --email you@example.com
$ earth watch apply -f earth.yaml
$ earth watch list
$ earth watch get <slug>
$ earth watch run <slug>
$ earth watch delete <slug> --yes
```

`init` applies the schema, deploys the Edge Function, sets the Copernicus and
runner secrets, stores the runner secret in Vault, and creates the cron jobs.
`login` stores the Supabase session in `~/.config/earth/watch-auth.json` (0600)
and refreshes it when needed. `apply` upserts the workspace, watch, metrics,
and resolved plans; re-applying keeps metric ids and series history. `run`
executes one watch synchronously through the Edge Function, and `delete`
removes the watch and its series after `--yes`.

The cron runner authenticates with `x-earthwatch-secret`. Owner-triggered runs
use the user's JWT; the Edge Function verifies workspace ownership before
executing the plan.

## Viewer

A watch comes with a viewer, but not a deployment. Every user gets a
**workspace**: a handle, a URL, a theme, and one of three layouts.

| Layout | URL | What it is |
| --- | --- | --- |
| Single watch | `/w/:slug` | A focused page for one observation. |
| Portfolio | `/u/:handle` | All public watches in one place. |
| Embed | `/embed/:slug` | A compact widget for the user's own site. |

```sql
workspaces (
  id uuid primary key,
  owner_id uuid references auth.users,
  handle text unique,          -- oscar
  display_name text,
  theme jsonb,                 -- accent, logo, title
  default_view text,           -- single | portfolio | embed
  custom_domain text,          -- optional
  viewer_url text,             -- where the static build is published
  created_at timestamptz
)
```

The workspace is a row in your Supabase, not a Vercel project. Unlisted watches
use a random `share_token`; public watches are readable with the anon key and
RLS; private watches require the owner. A custom domain points to your viewer
deployment, and `viewer_url` is the canonical public URL used by share links.

The viewer is a single self-contained HTML file. Build it, preview it, and
publish it to your own static host:

```console
$ earth watch viewer deploy --watch vineyard
$ earth watch viewer serve
$ earth watch viewer open --watch vineyard
$ earth watch workspace update --viewer-url https://viewer.example.com
```

`deploy` writes `earthwatch-viewer/index.html` with your Supabase URL, anon key,
workspace, and theme already embedded. `serve` previews it at
`http://127.0.0.1:8787`. Publish that file with Vercel, Netlify, GitHub Pages,
Cloudflare Pages, S3, or any web server, then save the public URL with
`workspace update --viewer-url`. `share` and `viewer open` use that URL.

Supabase Storage serves HTML as `text/plain` for security, so the viewer cannot
be hosted directly on `*.supabase.co`; the static export keeps hosting under
the user's control.

### Deploy through Plak CLI

If you use [Plak CLI](https://github.com/plakio/plak-cli), Earth can publish the
viewer through a Plak static site instead of a separate hosting account. Plak
owns the local site, the SSH remote, and the push (backup + tar over SSH):

```console
$ plak add earth --static
$ plak remote add prod --host example.com --user deploy --path /var/www/html
$ plak remote attach prod earth
$ earth watch viewer deploy --target plak --url https://earth.example.com
```

`deploy --target plak` writes the build into the Plak site's `public/` directory
(`earth` by default, or `--plak-site <name>`), runs `plak push <site> --yes`,
and saves `--url` as the workspace `viewer_url`. The remote web root must be
served over HTTPS for share links to work; locally, Plak serves the same build
at `https://<site>.localhost`. WordPress Plak sites are rejected.

## Target CLI

```console
$ earth watch init --supabase <project-ref>   # available now
$ earth watch login --email you@example.com    # available now
$ earth watch plan -f earth.yaml                # available now
$ earth watch apply -f earth.yaml               # available now
$ earth watch list                             # available now
$ earth watch get <slug>                       # available now
$ earth watch run <slug>                       # available now
$ earth watch delete <slug> --yes              # available now
$ earth watch share <slug> [--rotate]          # available now
$ earth watch usage                            # available now
$ earth watch workspace show                   # available now
$ earth watch workspace update --viewer-url    # available now
$ earth watch viewer deploy                    # available now (dir)
$ earth watch viewer deploy --target plak      # available now (Plak CLI push)
$ earth watch viewer serve                     # available now
$ earth watch viewer open                      # available now
```

`init` applies the schema, deploys the Edge Function, sets the Copernicus and
runner secrets, stores the runner secret in Vault, and creates the cron jobs.
Schema upgrades are tracked in `public.earthwatch_migrations`, so re-running
`init` only applies new migrations and redeploys the runner.

`plan` resolves each observation into the portable runtime plan; `apply` writes
it with the user's JWT. Both print their work with `--print`/`--dry-run` or
`--json` before touching anything. Hosted `list`, `get`, `run`, and `delete`
operate on the user's project. `usage` shows active watches, metric counts, and
estimated processing units per day. `viewer deploy` exports the static viewer;
hosting stays with the user.

## Target architecture

```text
earth.yaml
      │
      ▼
earth watch
      │  Supabase Auth + REST (RLS)
      ▼
Your Supabase (one project per user)
  ├─ watches / watch_metrics / watch_runs / watch_series
  ├─ Auth: anonymous or magic link
  ├─ RLS: owner writes, unlisted reads by share token
  ├─ Cron: run due watches + expire + purge
  └─ Edge Function: execute the resolved plan
      │
      └─ Copernicus Statistical API

Your viewer (static build, your hosting)
  ├─ /w/:slug · /u/:handle · /embed/:slug · /dashboard
  └─ reads your Supabase, never provisions infrastructure
```

The CLI resolves the semantic observation (collection, evalscript, bands,
resolution, interval) into a portable plan and stores it in the watch row. Your
Supabase Edge Function only executes that plan: it gets a CDSE token, posts the
request, normalizes the series, and sets `next_run_at`. The catalog stays in
`earth-cli`; Supabase does not need a second implementation.

A small worker running the `earth` binary is the fallback if a plan needs a
capability the Edge Function cannot provide.

What this deliberately does **not** do:

- a central Earthwatch database or account;
- one Supabase project per watch;
- one Vercel project per watch;
- an API server between the CLI and Supabase;
- a GitHub Actions runner as the production runtime;
- a permanent dashboard for a two-week question.

## Roadmap

| Version | Scope |
| --- | --- |
| **v0.1** | Watch spec, local `earth watch run`/`plan`, Supabase blueprint, Edge Function, `earth watch init`, magic-link login, `apply`, and hosted `get/list/delete/run`. |
| **v0.2 · now** | Viewer export/serve, workspace show/update, share rotation, usage estimates, incremental schema upgrades. |
| **v1.0** | More providers, team workspaces, viewer themes, declarative reconciliation. |

## Layout

```text
watch/
  spec.go                 watch YAML parsing and validation
  snapshot.go             local JSON snapshot contract
  assets.go               embedded Supabase blueprint
  supabase/
    migrations/           schema, RLS, quotas, TTL, share-token RPC
    functions/run-watches/ hosted executor and Deno tests
  schema/                 earth.yaml and resolved-plan schemas
  examples/               example watches and NDVI plan
  plan.md                 resolved-plan contract
  PLAN.md                 phased roadmap
internal/cli/watch.go     `earth watch` commands
```

The landing and demo viewer are intentionally not in this repository.

## License

Apache-2.0. See [LICENSE](../LICENSE).

Earthwatch is an independent project. Not affiliated with Earthwatch Institute.
