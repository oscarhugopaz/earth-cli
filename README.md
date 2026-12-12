# earth-cli

Developer-friendly CLI for programmable Earth observation using
[Supabase](https://supabase.com) as backend and [Plak](https://plak.io) for
publishing. Its `earth watch` mode runs scheduled observations on your own
Supabase project and publishes the viewer with Plak.

`earth` turns Earth observation data into a normal developer primitive. Instead
of learning STAC, Sentinel product naming, satellite bands, GeoTIFF, OData, or
Sentinel Hub internals before you can do anything useful, you ask for what you
want and let the tool figure out the details.

```console
$ earth observe vegetation --bbox -70.8,-33.6,-70.4,-33.3 --since 90d --resolution 20
Observation   vegetation
Provider      copernicus
Source        Sentinel-2 Level-2A
Collection    sentinel-2-l2a
Period        last 90 days
Area          -70.8,-33.6,-70.4,-33.3
Scenes        45
Mean cloud    68.3%
Best scene    2026-09-14
Cloud cover   0.1%
Scene ID      S2B_MSIL2A_20260914T143739_N0512_R096_T19HCC_20260914T195453
Bands         B04, B08
NDVI formula  (B08 - B04) / (B08 + B04)

NDVI series (sentinel-2-l2a, P10D)
FROM        TO          MEAN   MIN     MAX    SAMPLES
2026-07-05  2026-07-15  0.239  -1.000  1.000  2588194
2026-08-14  2026-08-24  0.280  -1.000  1.000  2588194
...
```

Nineteen semantic observations (vegetation, flood, burnt area, temperature,
atmosphere, water quality, land cover, ...) and twelve spectral indices, all
available through one CLI, with `--json` everywhere for scripting.

## Contents

- [What is Earth observation?](#what-is-earth-observation)
- [Providers](#providers)
- [Install](#install)
- [Usage](#usage)
  - [Discover collections](#discover-collections)
  - [Search items](#search-items)
  - [Observe](#observe)
  - [Compare](#compare)
  - [Change](#change)
  - [Watch (Earthwatch)](#watch-earthwatch)
  - [Machine-readable output](#machine-readable-output)
  - [Version](#version)
  - [Configuration check](#configuration-check)
  - [Shell completions](#shell-completions)
- [Agent skill](#agent-skill)
- [Configuration](#configuration)
- [Output philosophy](#output-philosophy)
- [Architecture](#architecture)
- [Development](#development)
  - [Releasing](#releasing)
- [Roadmap](#roadmap)
- [License](#license)

## What is Earth observation?

Earth observation (EO) is the collection of measurements about the planet taken
by satellites and other remote sensors. A single satellite pass produces
*scenes*: images in several spectral bands (visible, near-infrared, ...) plus
metadata such as acquisition time and cloud cover.

Almost every EO catalog today speaks [STAC](https://stacspec.org/), the
SpatioTemporal Asset Catalog. STAC is a great interchange format but a poor
user interface: to answer "is the vineyard ok?" you first need to know which
collection to use, which bands matter, and how to combine them.

`earth` sits on top of STAC and gives you both:

- low-level, scriptable access to catalogs (`search`, `collections`), and
- high-level, semantic observations (`observe vegetation`).

## Providers

The first provider is the **Copernicus Data Space Ecosystem (CDSE)**, queried
through its public STAC API. Copernicus is a *provider*, not the core
architecture: the CLI talks to an internal Earth Engine that registers
providers behind a common interface. Additional providers (NASA, Landsat,
Microsoft Planetary Computer, or any STAC-compatible catalog) can be added
without redesigning the CLI.

```console
$ earth providers
NAME        TYPE  STATUS
copernicus  stac  available
```

## Install

```bash
brew install oscarhugopaz/tap/earth-cli
```

Then upgrade with:

```bash
brew update
brew upgrade earth-cli
```

Prebuilt archives are also published for macOS and Linux (arm64 and amd64), so
an alternative is to download the archive for your platform from the
[releases page](https://github.com/oscarhugopaz/earth-cli/releases) and put the
`earth` binary on your `PATH`.

## Usage

### Discover collections

```console
$ earth collections --search sentinel
ID                         TITLE
sentinel-1-grd             Sentinel-1 Ground Range Detected (GRD)
sentinel-2-l2a             Sentinel-2 Level-2A
...
```

Inspect a single collection:

```console
$ earth collection sentinel-2-l2a
ID            sentinel-2-l2a
Title         Sentinel-2 Level-2A
License       other
Keywords      Copernicus, Sentinel, EU, ESA, Satellite, Global, Imagery, Reflectance
Spatial       -180,-90,180,90
Temporal      2015-06-27T10:25:31Z .. present
Item URL      https://stac.dataspace.copernicus.eu/v1/collections/sentinel-2-l2a/items
Queryables    https://stac.dataspace.copernicus.eu/v1/collections/sentinel-2-l2a/queryables
```

### Search items

```console
$ earth search \
    --collection sentinel-2-l2a \
    --bbox -70.8,-33.6,-70.4,-33.3 \
    --from 2026-09-01 \
    --to 2026-10-01
DATE        COLLECTION      CLOUD  ID
2026-09-29  sentinel-2-l2a  98.3   S2C_MSIL2A_20260929T143741_N0513_R096_T19HCD_20260929T174811
...
```

Relative windows and GeoJSON areas are supported too:

```bash
earth search --collection sentinel-2-l2a --bbox -70.8,-33.6,-70.4,-33.3 --since 30d
earth search --collection sentinel-2-l2a --area vineyard.geojson --since 30d
```

`--area` accepts GeoJSON `Polygon`, `MultiPolygon`, `Feature`, and
`FeatureCollection`. For discovery, its bounding box is used; intersects-based
searching can be added later without changing the command line.

Searches are paginated automatically against the STAC API and `--limit` caps
the total number of items returned. Transient API failures (429/5xx) are
retried with backoff, honoring `Retry-After`.

Inspect one item and its assets:

```console
$ earth item sentinel-2-l2a <item-id>
ID            S2C_MSIL2A_...
Collection    sentinel-2-l2a
Date          2026-09-29T14:37:41Z
Cloud cover   98.3%
Item URL      https://stac.dataspace.copernicus.eu/v1/collections/.../items/...

Assets (47)
NAME                TYPE             HREF
B04_10m             image/jp2        s3://eodata/...
...
```

`--json` includes full `asset_details` (href, type, title, roles).

### Observe

```bash
earth observe vegetation --area vineyard.geojson --since 90d
earth observe vegetation --bbox -70.8,-33.6,-70.4,-33.3 --since 90d --resolution 20
earth observe vegetation --area vineyard.geojson --since 90d --index ndmi
earth observe chlorophyll --bbox 10.4,45.5,10.8,45.8 --since 90d
earth observe land-cover --bbox 5.0,45.0,5.2,45.2 --from 2020-01-01 --to 2024-01-01
```

`observe` is the semantic layer. The name `vegetation` is resolved by the Earth
Engine to the appropriate provider collection (Sentinel-2 L2A on Copernicus)
and the appropriate observations. You do not need to know Sentinel-2 or
`B04`/`B08`.

Available observations (aliases in parentheses):

| Observation | Default index | Purpose |
| ----------- | ------------- | ------- |
| `vegetation` (`ndvi`) | NDVI | Vegetation vigor |
| `flood` (`water`) | MNDWI | Surface water extent |
| `burnt-area` (`fire`, `burn`, `burn-area`) | NBR | Burn severity |
| `moisture` | NDMI | Vegetation/soil moisture |
| `snow` (`ice`) | NDSI | Snow and ice extent |
| `urban` (`built-up`) | NDBI | Built-up / impervious surfaces |
| `crop` (`cropland`, `agriculture`) | GNDVI | Cropland vigor |
| `temperature` | LST (°C) | Land surface temperature (Sentinel-3 SLSTR) |
| `atmosphere` | NO2 column | Atmospheric trace gases (Sentinel-5P) |
| `methane` | CH4 (ppb) | Methane column |
| `ozone` | O3 (DU) | Ozone column |
| `carbon-monoxide` | CO | Carbon monoxide column |
| `sulfur-dioxide` | SO2 | Sulfur dioxide column |
| `soil-moisture` | SSM (% saturation) | Surface soil moisture (CLMS, Europe) |
| `land-cover` | Class | Dominant land cover class (CLMS, global, annual) |
| `water-quality` | TSI | Lake trophic state / eutrophication (CLMS, global) |
| `chlorophyll` | CHL (mg/m³) | Chlorophyll-a in water (Sentinel-3 OLCI) |
| `aerosol` | Aerosol index | Absorbing aerosols: smoke, dust (Sentinel-5P) |
| `water-temperature` | LSWT (°C) | Lake surface water temperature (CLMS) |

Most observations are Sentinel-2 reflectance indices. The others read a
dedicated product with their own collection, band and evalscript:
Sentinel-3 SLSTR land surface temperature, Sentinel-5P trace gases and aerosol
index, Sentinel-3 OLCI chlorophyll, and CLMS soil moisture, land cover, water
quality and water temperature (via Sentinel Hub BYOC). They do not apply the
Sentinel-2 scene classification mask, and each declares its own default
resolution and aggregation interval unless you override them.

`--index <name>` selects which spectral index to compute (default `ndvi`). Run
`earth indices` to list them:

| Index | Measures | Bands |
| ----- | -------- | ----- |
| `ndvi` | Vegetation vigor | B04, B08 |
| `gndvi` | Chlorophyll-sensitive vigor | B03, B08 |
| `evi` | Enhanced vegetation (less atmospheric noise) | B02, B04, B08 |
| `savi` | Vegetation over exposed soil | B04, B08 |
| `ndre` | Chlorophyll in dense canopies | B05, B08 |
| `ndmi` | Vegetation/soil moisture | B08, B11 |
| `ndwi` | Open water | B03, B08 |
| `mndwi` | Water in built-up areas | B03, B11 |
| `ndbi` | Built-up surfaces | B11, B08 |
| `ndsi` | Snow and ice | B03, B11 |
| `nbr` | Burn severity | B08, B12 |
| `nbr2` | Burn severity (SWIR) | B11, B12 |

There are two honest modes:

- **Without credentials**, it resolves the source scenes and reports scene
  counts, cloud statistics and the best (least cloudy) scene, plus the bands
  and formula a processor uses. It does **not** fabricate an NDVI value.
- **With Copernicus Sentinel Hub OAuth credentials**, it additionally computes
  NDVI (10-day aggregates by default) through the Statistical API, masking
  clouds, shadows and snow via the Scene Classification Layer:

  ```console
  $ export EARTH_COPERNICUS_CLIENT_ID=...
  $ export EARTH_COPERNICUS_CLIENT_SECRET=...
  $ earth observe vegetation --bbox -70.8,-33.6,-70.4,-33.3 --since 90d
  ...
  Bands         B04, B08
  NDVI formula  NDVI = (B08 - B04) / (B08 + B04)

  NDVI series (sentinel-2-l2a, P10D)
  FROM        TO          MEAN   MIN    MAX    SAMPLES
  2026-07-01  2026-07-11  0.610  0.420  0.780  8123
  ...
  ```

Create the OAuth client in the Sentinel Hub Services dashboard (User Settings →
OAuth clients → Client Credentials). The secret is shown only once; keep it in
the environment, never in the repository.

You can store the credentials in `~/.config/earth/config.yaml` instead of
exporting them every time (see [Configuration](#configuration)).

`observe` accepts cost-related controls for the derived index:

| Flag | Default | Purpose |
| ---- | ------- | ------- |
| `--resolution <m>` | observation-specific | Ground sample distance; coarser costs less |
| `--interval <P..>` | observation-specific | ISO8601 aggregation (for example `P10D`, `P30D`, `P1Y`) |
| `--dry-run` | off | Plan the request and estimate cost without spending quota |

```console
$ earth observe vegetation --area vineyard.geojson --since 90d --dry-run --resolution 20 --interval P30D
...
NDVI plan (dry run)
Index         NDVI
Collection    sentinel-2-l2a
Resolution    20m
Interval      P30D
Bands         B04, B08, SCL
Estimated cost ~2.24 PU (±25%)
```

Processing-unit estimates follow the Sentinel Hub model; the number of
acquisitions is assumed from a ~5-day revisit, so the estimate is a range, not
a promise. Your free CDSE account includes 10,000 PU/month.

The Statistical API also caps output at 2500 pixels per side, so a large area at
10 m is rejected before any quota is spent, with an actionable message and a
suggested resolution:

```
earth: requested area and --resolution 10m produce a 3715x3339 px output, above
the 2500 px per-side limit: increase --resolution (for example 15m) or reduce the area
```

> Derived products use the Sentinel Hub **Statistical API** at
> `https://sh.dataspace.copernicus.eu/statistics/v1`. CDSE migrated API paths
> away from `/api/v1/...` and retired the old `statistics.dataspace.copernicus.eu`
> host; if that ever changes again, override it with
> `EARTH_COPERNICUS_STATISTICS_URL`. Some products (CLMS) are served through
> Sentinel Hub BYOC collections.

### Compare

Compare two points in time over one area, or two areas over one window:

```console
$ earth compare --collection sentinel-2-l2a \
    --bbox -70.8,-33.6,-70.4,-33.3 --since 90d --against-since 180d \
    --index ndvi --interval P30D --resolution 20

Collection    sentinel-2-l2a
Provider      copernicus
Index         NDVI

Side A
  Period      2026-07-04 to 2026-10-02
  Area        -70.8,-33.6,-70.4,-33.3
  Scenes      45
  Mean cloud  68.3%
  Mean index  0.154

Side B
  Period      2026-04-05 to 2026-10-02
  Scenes      60
  Mean index  0.177

Difference (B − A)
Absolute      +0.023
Relative      +14.7%
```

`compare` reuses the index engine, so it needs credentials to produce the mean
index; without them it still reports scenes and cloud cover per side.

### Change

Measure change over one area between two time windows, using the distribution
(p10/p50/p90) rather than only the mean, so localized change is visible even
when the average barely moves:

```console
$ earth change --observation vegetation --area vineyard.geojson \
    --before-from 2026-05-01 --before-to 2026-06-01 \
    --after-from 2026-08-01 --after-to 2026-09-01

Observation   vegetation
Collection    sentinel-2-l2a
Index         NDVI

Before
  Period      2026-05-01 to 2026-06-01
  Scenes      9
  Mean        0.306
  p10/p50/p90 0.151 / 0.281 / 0.516

After
  Period      2026-08-01 to 2026-09-01
  Scenes      8
  Mean        0.444
  p10/p50/p90 0.144 / 0.446 / 0.716

Change (After − Before)
Mean          +0.138
Median (p50)  +0.165
```

`--observation` accepts the same names as `observe` (`vegetation`, `flood`,
`burnt-area`, `temperature`, `chlorophyll`, ...). `--dry-run` counts scenes for
both windows without spending quota.

### Watch (Earthwatch)

`earth watch` is part of **earth-cli**, an open-source CLI and reference stack
for ephemeral Earth observation. It runs on your own
[Supabase](https://supabase.com) project, and its viewer can be published with
[Plak](https://plak.io) (`earth watch viewer deploy --target
plak`) or any static host; there is no central account.

`earth watch` turns an `earth.yaml` definition into a reproducible watch:
an area, one to three observations, a rolling window, a cadence, and a TTL. The
local command executes the watch once and writes a snapshot:

```console
$ earth watch validate -f watch/examples/vineyard.yaml
$ earth watch run -f watch/examples/vineyard.yaml

watch vineyard
  title     Valle de Colchagua
  area      -70.8,-33.6,-70.4,-33.3
  metrics   vegetation, moisture
  window    90d · every 24h · ttl 14d
  expires   2026-12-25 00:54 UTC
  output    data/vineyard.json
  vegetation  NDVI 0.013 · 46 scenes · 58.9% cloud
```

The snapshot is the same JSON shape used by the Earthwatch demo viewer.
`--out` changes the directory and `--json` prints the snapshot to stdout.

Use `earth watch plan -f earth.yaml` to inspect the portable runtime plans and
their processing-unit estimate before writing anything to Supabase.

The hosted runtime is optional and intentionally **bring your own**:

- your Supabase project holds the watches, series, RLS, Cron, and Edge Function;
- your Copernicus credentials pay for processing;
- Plak (or your static host) serves the viewer;
- there is no central Earthwatch database or account.

The schema, resolved-plan contract, `run-watches` Edge Function, and examples
live in [`watch/`](watch/). Point the CLI at your project once, sign in with a
magic link, and apply the watch:

```console
$ earth watch init --supabase <project-ref>
$ earth watch login --email you@example.com
$ earth watch apply -f watch/examples/vineyard.yaml
$ earth watch list
$ earth watch get vineyard
$ earth watch run vineyard
```

`apply` writes the workspace, watch, metrics, and resolved plans with your own
JWT. The Edge Function executes them on the cron schedule, and `run <slug>`
executes one watch synchronously.

Build the static viewer with `earth watch viewer deploy`, preview it with
`earth watch viewer serve`, and publish `earthwatch-viewer/index.html` on your
own hosting. Then point the workspace at it:

```console
$ earth watch viewer deploy --watch vineyard
$ earth watch workspace update --viewer-url https://viewer.example.com
$ earth watch share vineyard
```

If you use Plak CLI, `--target plak` pushes the build through `plak push` to
the static site's attached remote:

```console
$ plak remote attach prod earth
$ earth watch viewer deploy --target plak --url https://earth.example.com
```

`usage` shows quota and processing-unit estimates. A watch can also declare a
signed webhook and a change threshold:

```yaml
spec:
  webhook: https://hooks.example.com/earthwatch
  alert:
    change_percent: 15
```

See [`watch/README.md`](watch/README.md) for the full design.

### Machine-readable output

Every data-producing command supports `--json`, on stdout, without styling:

```bash
earth collections --json | jq '.[].id'
earth search --collection sentinel-2-l2a --bbox -70.8,-33.6,-70.4,-33.3 --since 30d --json | jq '.[0].id'
earth observe vegetation --area vineyard.geojson --since 90d --json | jq '.best_scene'
earth observe chlorophyll --bbox 10.4,45.5,10.8,45.8 --since 90d --json | jq '.index.intervals'
earth indices --json | jq '.[].name'
earth compare --collection sentinel-2-l2a --bbox -70.8,-33.6,-70.4,-33.3 --since 30d --against-since 90d --json
earth providers --json
earth version --json
```

### Version

```console
$ earth version
earth version 0.6.1
```

`earth version --json` also reports the commit and build date; those are
injected by the release process rather than hard-coded.

### Configuration check

```console
$ earth config
Default provider copernicus
Config file   /home/oscar/.config/earth/config.yaml
Config found  yes

Provider      copernicus
STAC URL      https://stac.dataspace.copernicus.eu/v1
Client ID     …4616
Credentials   yes
```

Secrets are never printed: the client secret is reported only as a boolean.

### Shell completions

```bash
earth completion bash
earth completion zsh
earth completion fish
```

Homebrew installs completions automatically.

## Agent skill

Earth includes a portable `earth` skill in its binary. Install it offline:

```bash
earth skill install                    # .agents/skills/earth/SKILL.md
earth skill install --global           # ~/.agents/skills/earth/SKILL.md
earth skill install --agent claude
earth skill install --agent codex
earth skill install --agent opencode
earth skill install --agent pi
earth skill install --agent hermes
earth skill install --all
earth skill install --global --all
```

The default scope is the **current working directory**, not necessarily the
repository root. No agent executable is required. The skill teaches discovery,
observations, comparisons, configuration, downloads, quota controls, and honest
interpretation of measurements.

| `--agent` | Project location | Global location |
| --- | --- | --- |
| `agents` (default), `codex` | `.agents/skills/earth` | `~/.agents/skills/earth` |
| `claude` | `.claude/skills/earth` | `~/.claude/skills/earth` |
| `opencode` | `.opencode/skills/earth` | `~/.config/opencode/skills/earth` |
| `pi` | `.pi/skills/earth` | `~/.pi/agent/skills/earth` |
| `hermes` | `.hermes/skills/earth` | `~/.hermes/skills/earth` |

Global pi and Hermes destinations respect `PI_CODING_AGENT_DIR` and
`HERMES_HOME`, respectively. Other custom discovery paths are not inferred.

`--all` installs into shared `.agents` and `.claude` locations; globally it
also installs into Hermes. Shared locations cover Codex, OpenCode and pi, and
project `.agents` covers Hermes after project trust. Identical destination paths
are deduplicated. `--agent` and `--all` are mutually exclusive.

Identical files are left untouched. Different content requires `--force`;
only `SKILL.md` is replaced, never other files. Symlinks and non-regular files
are rejected even with `--force`. Conflicts are checked across all destinations
before writing; an I/O failure may still leave earlier destinations installed.
`--json` returns an array of `{path, status}` (`installed`, `updated`, or
`unchanged`). With Homebrew, installation and upgrades run
`earth skill install --global --all --force` automatically
(`post_install_steps` in the formula); with a manually downloaded binary,
run it once yourself after upgrading to refresh the bundled skill.

Installation does **not** alter agent configuration or grant project trust.
For Hermes project discovery, run installation from the Git repository root
(the nearest ancestor containing `.git`); Hermes does not discover these skills
outside a Git project or from arbitrary nested directories. Hermes may require
`hermes skills trust`, and pi may request project trust.
Follow the agent's own prompt; restart or reload it if needed for discovery.

## Configuration

`earth` works with no configuration file. Optional configuration lives at:

```
$XDG_CONFIG_HOME/earth/config.yaml
# or
~/.config/earth/config.yaml
```

```yaml
default_provider: copernicus

providers:
  copernicus:
    stac_url: https://stac.dataspace.copernicus.eu/v1
    # Optional: enable authenticated derived products (NDVI, temperature, ...).
    # Prefer the environment variables below for secrets.
    # client_id: ...
    # client_secret: ...
```

Environment variables override the file:

Additional public STAC APIs can be configured without code:

```yaml
providers:
  planetary:
    stac_url: https://planetarycomputer.microsoft.com/api/stac/v1
```

Use `earth --provider planetary collections` or
`earth --provider planetary search --collection sentinel-2-l2a --bbox -70.8,-33.6,-70.4,-33.3 --since 30d --limit 5`.
Generic providers support discovery only; semantic observations and Sentinel Hub
processing remain Copernicus-specific. This is not a Planetary Computer asset
signing integration. The catalog must support STAC API collection/item endpoints
and POST search; authentication for other catalogs is not implemented.

Download an HTTP(S) asset with
`earth item <collection> <id> --download thumbnail --download-dir ./out`.
S3 assets require external tooling. Downloads honor `--timeout`, never overwrite
existing files, and discard partial files on failure. With `--json`, the result
contains `asset`, `path`, and `bytes`.

`--verbose` (or `--debug`) writes request/status/retry diagnostics to stderr,
leaving JSON stdout clean. Headers, bodies, URL credentials and query strings
are not logged.

| Variable                            | Purpose                                        |
| ----------------------------------- | ---------------------------------------------- |
| `EARTH_PROVIDER`                    | Default provider                               |
| `EARTH_COPERNICUS_STAC_URL`         | Override the Copernicus STAC endpoint           |
| `EARTH_COPERNICUS_CLIENT_ID`        | Copernicus Sentinel Hub OAuth client id         |
| `EARTH_COPERNICUS_CLIENT_SECRET`    | Copernicus Sentinel Hub OAuth client secret     |
| `EARTH_COPERNICUS_TOKEN_URL`        | Override the OAuth token endpoint (advanced)    |
| `EARTH_COPERNICUS_STATISTICS_URL`   | Override the Statistical API endpoint (advanced)|
| `NO_COLOR`                          | Disable ANSI colors                             |

Secrets are read from the environment first and are never written to the cache
or to the repository. The OAuth token is kept in memory for the lifetime of the
process.

## Output philosophy

- Results go to **stdout**; diagnostics go to **stderr**.
- Human output is concise and pipe-friendly.
- Machine output is stable JSON, free of ANSI styling.
- Colors are disabled when stdout is not a terminal, when `--json` is used, or
  when `NO_COLOR` is set.
- Exit codes: `0` success, `1` operational error, `2` usage error.
- Errors are actionable, for example:

  ```
  earth: invalid bbox "bad": expected minLon,minLat,maxLon,maxLat
  earth: Copernicus STAC request failed: HTTP 503 Service Unavailable
  ```

## Architecture

```
CLI (cobra commands, rendering)
        |
        v
Earth Engine  (provider + observation registries)
        |
        +-- Provider interface (discovery: Collections/Search/Item)
        |      |                 (optional: IndexProvider for derived products)
        |      +-- Copernicus (STAC + Sentinel Hub Statistical API + BYOC)
        |      +-- future providers (NASA, Planetary Computer, ...)
        |
        +-- Observations (declarative definitions)
        |      +-- vegetation, flood, burnt-area, moisture, snow, urban, crop
        |      +-- temperature, atmosphere, methane, ozone, carbon-monoxide,
        |      |   sulfur-dioxide, aerosol
        |      +-- soil-moisture, land-cover, water-quality, water-temperature,
        |          chlorophyll
        |
        +-- Spectral indices (Sentinel-2 catalog): ndvi, gndvi, evi, savi, ndre,
            ndmi, ndwi, mndwi, ndbi, ndsi, nbr, nbr2
```

Observations are declarative: each declares the provider collection, the
default index (or custom evalscript/unit for thermal, atmospheric and CLMS
products), the default resolution and aggregation interval, and optional class
labels for categorical products such as land cover. Adding an observation is a
data change, not new plumbing.

Layout:

```
cmd/earth/                    entry point
internal/cli/                 cobra commands, time-window parsing, rendering
internal/engine/              provider + observation/resolver wiring
internal/provider/            provider interface and normalized domain types
internal/providers/copernicus/ CDSE STAC client, OAuth, Statistical API, BYOC
internal/observation/         semantic observations (declarative definitions)
internal/index/               Sentinel-2 spectral index catalog and evalscripts
internal/geometry/            bbox and GeoJSON parsing
internal/config/              defaults, XDG file, env overrides
internal/output/              tables, JSON, color detection
internal/skill/               embedded agent skill and safe offline installation
watch/                        Earthwatch spec, local runner, Supabase blueprint,
                              Plak viewer deploy
internal/apperr/              errors with process exit codes
internal/version/             build-time version metadata
```

The MVP intentionally avoids native geospatial dependencies (GDAL and friends)
so `brew install earth-cli` stays a lightweight standalone binary.

## Development

Requires Go 1.26.10 or newer. Go only receives security fixes for the two most
recent major releases, so the floor moves with each new Go release; the patch
level is part of the floor because earlier 1.26 releases ship a standard library
with known vulnerabilities. With the default `GOTOOLCHAIN=auto`, an older toolchain
downloads the required patch automatically.

```bash
make build      # build bin/earth
make test       # go test ./...
make test-integration   # opt-in live Copernicus STAC tests
make vet        # go vet ./...
make vuln       # govulncheck (stdlib + dependencies)
make check      # test + vet + build
make snapshot   # GoReleaser snapshot build
```

Or directly:

```bash
go run ./cmd/earth --help
go test ./...
EARTH_INTEGRATION=1 go test ./internal/providers/copernicus/
```

Normal unit tests never touch the network. The integration tests are explicitly
opt-in via `EARTH_INTEGRATION=1` and only hit the public Copernicus STAC API
with small queries.

### Releasing

Releases are automated. See [docs/RELEASING.md](docs/RELEASING.md). In short:

```bash
git tag v0.1.0
git push origin v0.1.0
```

GitHub Actions then runs the tests, builds archives with GoReleaser, publishes
the GitHub Release with SHA256 checksums, and updates the Homebrew formula in
`oscarhugopaz/homebrew-tap`.

## Roadmap

Already implemented (see [TODO.md](TODO.md) for the full list): nineteen semantic
observations, twelve Sentinel-2 indices, `search`/`collections`/`collection`/
`item`, `compare`, `change`, OAuth-authenticated derived products, local
`earth watch run`, and automatic releases to Homebrew.

Still planned, and not claimed anywhere in the CLI:

- additional EO providers (NASA, Landsat, Microsoft Planetary Computer);
- open-ocean sea-surface temperature (needs a confirmed marine product/band);
- remote/local raster processing for products the Statistical API cannot serve;
- hosted Earthwatch commands on the user's own Supabase — `init`, `plan`,
  `login`, `apply`, `list`, `get`, `delete`, `share`, `usage`, `workspace`,
  `viewer`, and `run <slug>` are implemented;
- declarative Earth observation as code (`earth.yaml`, `earth plan`,
  `earth apply`);
- MCP integration so agents can use Earth observation as a tool.

`earth-cli` remains independently useful; the hosted watch workflow is optional
and runs on the user's own Supabase, with the viewer published through Plak
or the user's own static host.

See [TODO.md](TODO.md) for the concrete, prioritized backlog.

## License

Apache-2.0. See [LICENSE](LICENSE).
