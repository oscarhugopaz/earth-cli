import {
  buildStatisticsRequest,
  changePercent,
  durationToMs,
  isPrivateWebhookHost,
  normalizeStatistics,
  validatePlan,
  type Plan,
} from "./lib.ts";

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) {
    throw new Error(message);
  }
}

function assertEquals(actual: unknown, expected: unknown, message: string): void {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) {
    throw new Error(`${message}: got ${JSON.stringify(actual)}, want ${JSON.stringify(expected)}`);
  }
}

const plan: Plan = {
  version: 1,
  provider: "copernicus",
  observation: "vegetation",
  index: "ndvi",
  title: "NDVI",
  collection: "sentinel-2-l2a",
  processing_collection: "sentinel-2-l2a",
  evalscript: "//VERSION=3",
  output_id: "ndvi",
  unit: "index",
  formula: "(B08 - B04) / (B08 + B04)",
  bbox: [-70.8, -33.6, -70.4, -33.3],
  window: "90d",
  interval: "P10D",
  resolution_m: 20,
  percentiles: ["10", "50", "90"],
};

Deno.test("durationToMs understands h/d/w", () => {
  assertEquals(durationToMs("12h"), 12 * 3_600_000, "12h");
  assertEquals(durationToMs("90d"), 90 * 86_400_000, "90d");
  assertEquals(durationToMs("2w"), 2 * 604_800_000, "2w");
});

Deno.test("durationToMs rejects junk", () => {
  let failed = false;
  try {
    durationToMs("90 days");
  } catch {
    failed = true;
  }
  assert(failed, "expected an invalid duration error");
});

type StatisticsRequest = {
  input: {
    bounds: { bbox: number[] };
    data: Array<{ type: string }>;
  };
  aggregation: {
    evalscript: string;
    aggregationInterval: { of: string };
    resx: number;
    resy: number;
  };
  calculations: {
    default: {
      statistics: {
        default: {
          percentiles: { k: number[] };
        };
      };
    };
  };
};

Deno.test("buildStatisticsRequest matches the Statistical API shape", () => {
  const request = buildStatisticsRequest(plan, {
    bbox: plan.bbox,
    from: "2026-09-11T00:00:00.000Z",
    to: "2026-12-10T00:00:00.000Z",
    interval: "P10D",
    resolutionM: 20,
  }) as StatisticsRequest;

  assertEquals(request.input.bounds.bbox, plan.bbox, "bbox");
  assertEquals(request.input.data[0].type, "sentinel-2-l2a", "collection");
  assertEquals(request.aggregation.evalscript, "//VERSION=3", "evalscript");
  assertEquals(request.aggregation.aggregationInterval.of, "P10D", "interval");
  assertEquals(
    request.calculations.default.statistics.default.percentiles.k,
    [10, 50, 90],
    "percentiles",
  );
  assert(request.aggregation.resx > 0 && request.aggregation.resy > 0, "resolution in degrees");
});

Deno.test("normalizeStatistics handles numbers, strings and NaN placeholders", () => {
  const payload = {
    data: [
      {
        interval: { from: "2026-09-11T00:00:00Z", to: "2026-09-21T00:00:00Z" },
        outputs: {
          ndvi: {
            bands: {
              B0: {
                stats: {
                  mean: 0.32,
                  min: 0.1,
                  max: 0.9,
                  stDev: 0.12,
                  sampleCount: 1234,
                  percentiles: { "10.0": 0.15, "50.0": 0.3, "90.0": 0.46 },
                },
              },
            },
          },
        },
      },
      {
        interval: { from: "2026-09-21T00:00:00Z", to: "2026-10-01T00:00:00Z" },
        outputs: {
          ndvi: {
            bands: {
              B0: {
                stats: {
                  mean: "NaN",
                  min: "NaN",
                  max: "NaN",
                  stDev: "NaN",
                  sampleCount: "0",
                },
              },
            },
          },
        },
      },
    ],
  };

  const points = normalizeStatistics(payload, "ndvi");
  assertEquals(points.length, 2, "points");
  assertEquals(points[0].mean, 0.32, "mean");
  assertEquals(points[0].p10, 0.15, "p10");
  assertEquals(points[0].samples, 1234, "samples");
  assertEquals(points[1].mean, null, "NaN mean");
  assertEquals(points[1].samples, 0, "zero samples");
});

Deno.test("validatePlan rejects unsupported versions", () => {
  assertEquals(validatePlan(plan), null, "valid plan");
  const bad = { ...plan, version: 2 };
  assert(validatePlan(bad) !== null, "expected a version error");
});

Deno.test("changePercent handles direction, zero, and missing values", () => {
  assert(changePercent(110, 100) === 10, "positive change");
  assert(changePercent(90, 100) === -10, "negative change");
  assert(changePercent(100, 0) === null, "zero baseline");
  assert(changePercent(null, 100) === null, "missing latest");
  assert(changePercent(100, null) === null, "missing previous");
});

Deno.test("isPrivateWebhookHost blocks local and private ranges", () => {
  assert(isPrivateWebhookHost("localhost"), "localhost");
  assert(isPrivateWebhookHost("api.local"), "mDNS");
  assert(isPrivateWebhookHost("127.0.0.1"), "loopback");
  assert(isPrivateWebhookHost("10.0.0.5"), "private 10/8");
  assert(isPrivateWebhookHost("172.16.4.2"), "private 172.16/12");
  assert(isPrivateWebhookHost("192.168.1.7"), "private 192.168/16");
  assert(isPrivateWebhookHost("fe80::1"), "link-local IPv6");
  assert(!isPrivateWebhookHost("hooks.example.com"), "public host");
  assert(!isPrivateWebhookHost("8.8.8.8"), "public IP");
});
