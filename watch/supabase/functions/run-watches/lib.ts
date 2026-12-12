// Pure helpers for the Earthwatch runner. No Deno or Supabase imports here, so
// these functions can be tested without the Edge runtime.

export interface Plan {
  version: number;
  provider: string;
  observation: string;
  index?: string;
  title?: string;
  collection: string;
  processing_collection: string;
  evalscript: string;
  output_id: string;
  unit?: string;
  formula?: string;
  bbox: number[];
  window: string;
  interval: string;
  resolution_m: number;
  percentiles?: string[];
  mask?: string | null;
  estimated_pu?: number;
  created_with?: string;
}

export interface WatchRow {
  id: string;
  slug: string;
  bbox: number[];
  window_label: string;
  cadence: string;
  ttl: string;
  expires_at: string;
  status: string;
}

export interface WatchMetricRow {
  id: string;
  watch_id: string;
  observation: string;
  index_name: string | null;
  resolution_m: number | null;
  aggregation_interval: string | null;
  plan: Plan;
}

export interface SeriesPoint {
  from: string;
  to: string;
  mean: number | null;
  min: number | null;
  max: number | null;
  stdev: number | null;
  p10: number | null;
  p50: number | null;
  p90: number | null;
  samples: number | null;
}

export interface StatisticsInput {
  bbox: number[];
  from: string;
  to: string;
  interval: string;
  resolutionM: number;
}

export interface MetricSummary {
  metric_id: string;
  observation: string;
  index: string | null;
  intervals: number;
  latest_mean: number | null;
  previous_mean?: number | null;
  change_percent?: number | null;
  alert?: boolean;
  error?: string;
}

export function isPrivateWebhookHost(hostname: string): boolean {
  const host = hostname.toLowerCase();
  if (host === "localhost" || host.endsWith(".local") || host === "metadata.google.internal") {
    return true;
  }
  if (/^127\./.test(host) || /^10\./.test(host) || /^192\.168\./.test(host) || /^169\.254\./.test(host)) {
    return true;
  }
  if (/^172\.(1[6-9]|2[0-9]|3[01])\./.test(host)) {
    return true;
  }
  return host === "::1" || host.startsWith("fc") || host.startsWith("fd") || host.startsWith("fe80");
}

export function changePercent(latest: number | null, previous: number | null): number | null {
  if (latest === null || previous === null || !Number.isFinite(latest) || !Number.isFinite(previous)) {
    return null;
  }
  if (previous === 0) return null;
  return ((latest - previous) / Math.abs(previous)) * 100;
}

export function durationToMs(raw: string): number {
  const match = /^([0-9]+)([hdw])$/.exec(raw.trim());
  if (!match) {
    throw new Error(`invalid duration "${raw}"`);
  }
  const amount = Number(match[1]);
  if (!Number.isFinite(amount) || amount <= 0) {
    throw new Error(`invalid duration "${raw}"`);
  }
  const factor = match[2] === "h" ? 3_600_000 : match[2] === "d" ? 86_400_000 : 604_800_000;
  return amount * factor;
}

export function metresToDegrees(metres: number, bbox: number[]): number {
  if (!Number.isFinite(metres) || metres <= 0 || !Array.isArray(bbox) || bbox.length !== 4) {
    return 0;
  }
  const centreLat = (bbox[1] + bbox[3]) / 2;
  const cosLat = Math.max(Math.cos((centreLat * Math.PI) / 180), 0.01);
  return metres / (111_320 * cosLat);
}

export function validatePlan(plan: Plan | null | undefined): string | null {
  if (!plan || typeof plan !== "object") {
    return "plan is not an object";
  }
  if (plan.version !== 1) {
    return `unsupported plan version ${String(plan.version)}`;
  }
  if (plan.provider !== "copernicus") {
    return `unsupported provider ${String(plan.provider)}`;
  }
  if (!plan.evalscript || typeof plan.evalscript !== "string") {
    return "plan.evalscript is missing";
  }
  if (!plan.output_id || typeof plan.output_id !== "string") {
    return "plan.output_id is missing";
  }
  if (!plan.processing_collection && !plan.collection) {
    return "plan.processing_collection is missing";
  }
  if (!Array.isArray(plan.bbox) || plan.bbox.length !== 4) {
    return "plan.bbox must have 4 numbers";
  }
  if (!(plan.resolution_m > 0)) {
    return "plan.resolution_m must be positive";
  }
  return null;
}

export function buildStatisticsRequest(plan: Plan, input: StatisticsInput): Record<string, unknown> {
  const percentiles = (plan.percentiles ?? [])
    .map((value) => Number(value))
    .filter((value) => Number.isFinite(value));

  const statistics = percentiles.length
    ? { percentiles: { k: percentiles } }
    : {};

  const resolutionDeg = metresToDegrees(input.resolutionM, input.bbox);

  return {
    input: {
      bounds: {
        bbox: input.bbox,
        properties: {
          crs: "http://www.opengis.net/def/crs/EPSG/0/4326",
        },
      },
      data: [
        {
          type: plan.processing_collection || plan.collection,
        },
      ],
    },
    aggregation: {
      timeRange: {
        from: input.from,
        to: input.to,
      },
      aggregationInterval: {
        of: input.interval,
      },
      evalscript: plan.evalscript,
      resx: resolutionDeg,
      resy: resolutionDeg,
    },
    calculations: {
      default: {
        statistics: {
          default: statistics,
        },
      },
    },
  };
}

export function normalizeStatistics(payload: unknown, outputId: string): SeriesPoint[] {
  const root = payload as { data?: unknown } | null;
  const buckets = Array.isArray(root?.data) ? root.data : [];
  const points: SeriesPoint[] = [];

  for (const bucket of buckets) {
    if (!bucket || typeof bucket !== "object") continue;
    const interval = (bucket as { interval?: { from?: unknown; to?: unknown } }).interval;
    const from = typeof interval?.from === "string" ? interval.from : null;
    const to = typeof interval?.to === "string" ? interval.to : null;
    if (!from || !to) continue;

    const outputs = (bucket as { outputs?: Record<string, unknown> }).outputs;
    const output = outputs?.[outputId] as { bands?: Record<string, unknown> } | undefined;
    const bands = output?.bands;
    const firstBand = bands && typeof bands === "object" ? Object.values(bands)[0] : undefined;
    const stats = (firstBand as { stats?: Record<string, unknown> } | undefined)?.stats ?? {};
    const percentiles = (stats.percentiles ?? {}) as Record<string, unknown>;

    points.push({
      from,
      to,
      mean: flexFloat(stats.mean),
      min: flexFloat(stats.min),
      max: flexFloat(stats.max),
      stdev: flexFloat(stats.stDev),
      p10: flexFloat(pickPercentile(percentiles, "10")),
      p50: flexFloat(pickPercentile(percentiles, "50")),
      p90: flexFloat(pickPercentile(percentiles, "90")),
      samples: flexInt(stats.sampleCount),
    });
  }

  return points;
}

export function flexFloat(value: unknown): number | null {
  if (typeof value === "number") {
    return Number.isFinite(value) ? value : null;
  }
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (!trimmed) return null;
    const parsed = Number(trimmed);
    return Number.isFinite(parsed) ? parsed : null;
  }
  return null;
}

export function flexInt(value: unknown): number | null {
  const parsed = flexFloat(value);
  return parsed === null ? null : Math.trunc(parsed);
}

function pickPercentile(percentiles: Record<string, unknown>, key: string): unknown {
  return percentiles[`${key}.0`] ?? percentiles[key];
}
