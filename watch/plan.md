# Resolved plan

`earth-cli` resolves a semantic observation (`vegetation`, `flood`, ...) into a
portable JSON plan. The plan is stored in `watch_metrics.plan` and executed by
the Supabase Edge Function. The Edge Function does not know about observation
names or spectral indices; it only knows how to execute a plan.

This keeps the catalog in `earth-cli` and avoids a second implementation in
TypeScript.

## Shape

```json
{
  "version": 1,
  "provider": "copernicus",
  "observation": "vegetation",
  "index": "ndvi",
  "title": "NDVI",
  "collection": "sentinel-2-l2a",
  "processing_collection": "sentinel-2-l2a",
  "evalscript": "//VERSION=3\nfunction setup() { ... }",
  "output_id": "ndvi",
  "unit": "index",
  "formula": "(B08 - B04) / (B08 + B04)",
  "bbox": [-70.8, -33.6, -70.4, -33.3],
  "window": "90d",
  "interval": "P10D",
  "resolution_m": 20,
  "percentiles": ["10", "50", "90"],
  "mask": "SCL",
  "estimated_pu": 0.42,
  "created_with": "earth-cli 0.6.1"
}
```

| Field | Meaning |
| --- | --- |
| `version` | Plan contract version. `1` today. |
| `provider` | `copernicus` today. Future providers add their own executor. |
| `observation` | Semantic name, for display and debugging. |
| `index` | Resolved spectral index, e.g. `ndvi`. |
| `title` | Human title, e.g. `NDVI`. |
| `collection` | STAC discovery collection. |
| `processing_collection` | Collection used by the processing API. |
| `evalscript` | Exact Sentinel Hub evalscript. |
| `output_id` | Output band id produced by the evalscript. |
| `unit` | `index`, `°C`, `mol/m²`, `ppb`, ... |
| `formula` | Human-readable formula for the viewer. |
| `bbox` | `[minLon, minLat, maxLon, maxLat]` in WGS84. |
| `window` | Rolling window at execution time, e.g. `90d`. |
| `interval` | ISO8601 aggregation interval, e.g. `P10D`. |
| `resolution_m` | Ground sample distance in metres. |
| `percentiles` | Percentiles requested from the API. |
| `mask` | Optional mask description, e.g. `SCL`. The evalscript applies it. |
| `estimated_pu` | Informational processing-unit estimate from the CLI. |
| `created_with` | CLI version that produced the plan. |

## SQL mapping

The plan lives in `watch_metrics.plan`. The surrounding row stores the
user-facing fields:

| Watch field | SQL column | API name |
| --- | --- | --- |
| window | `watches.window_label` | `window` |
| every | `watches.cadence` | `every` |
| interval | `watch_metrics.aggregation_interval` | `interval` |

The Edge Function reads the watch row for `bbox`, `window_label`, and `cadence`,
and the metric plan for `evalscript`, `processing_collection`, `output_id`,
`resolution_m`, `interval`, and `percentiles`.

## Execution

At run time the Edge Function:

1. Computes `from = now - window` and `to = now`.
2. Gets a CDSE OAuth token with the project's client credentials.
3. Posts the evalscript and input to the Copernicus Statistical API.
4. Normalizes each interval into `watch_series`.
5. Records the run in `watch_runs` and sets `next_run_at`.

The plan contains no secrets. CDSE credentials live in Supabase Edge Function
secrets, never in the plan, the viewer, or the browser.

## Validation

The JSON Schema is in [`schema/plan.schema.json`](schema/plan.schema.json).
The NDVI example is in [`examples/plan.ndvi.json`](examples/plan.ndvi.json).
