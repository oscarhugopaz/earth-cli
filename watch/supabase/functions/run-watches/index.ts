// Earthwatch runner: claims due watches, executes their resolved plans against
// the Copernicus Statistical API, and stores the normalized series.
//
// Deploy:
//   supabase functions deploy run-watches
//
// Secrets:
//   CDSE_CLIENT_ID
//   CDSE_CLIENT_SECRET
//   EARTHWATCH_RUNNER_SECRET (recommended; sent as x-earthwatch-secret)
//
// The cron runner authenticates with x-earthwatch-secret. An authenticated
// workspace owner can also request one watch with their Supabase JWT:
//   { "mode": "run-watch", "slug": "vineyard" }
//
// The function is server-to-server. It never serves the viewer and never
// exposes the service role key.

// deno-lint-ignore no-import-prefix
import { createClient } from "npm:@supabase/supabase-js@2";

import {
  buildStatisticsRequest,
  changePercent,
  durationToMs,
  isPrivateWebhookHost,
  normalizeStatistics,
  validatePlan,
  type MetricSummary,
  type Plan,
  type SeriesPoint,
  type WatchMetricRow,
  type WatchRow,
} from "./lib.ts";

// The runner talks to a per-user Supabase project. Generated Database types are
// not part of the blueprint, so keep the client loose and validate rows here.
// deno-lint-ignore no-explicit-any
type SupabaseClient = any;

interface WatchResult {
  watch: string;
  status: "ok" | "partial" | "error" | "skipped";
  metrics: number;
  intervals: number;
  alert?: boolean;
  details?: MetricSummary[];
  error?: string;
}

const CDSE_TOKEN_URL = Deno.env.get("CDSE_TOKEN_URL") ??
  "https://identity.dataspace.copernicus.eu/auth/realms/CDSE/protocol/openid-connect/token";
const CDSE_STATISTICS_URL = Deno.env.get("CDSE_STATISTICS_URL") ??
  "https://sh.dataspace.copernicus.eu/statistics/v1";

const DEFAULT_BATCH = 3;
const MAX_BATCH = 5;

let tokenCache = { token: "", expiresAt: 0 };

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json; charset=utf-8" },
  });
}

function message(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function authorized(req: Request): boolean {
  const secret = Deno.env.get("EARTHWATCH_RUNNER_SECRET");
  if (secret) {
    return req.headers.get("x-earthwatch-secret") === secret;
  }

  // Defense in depth when the custom secret is not configured. Supabase's
  // gateway also verifies the JWT by default.
  const serviceKey = Deno.env.get("SUPABASE_SERVICE_ROLE_KEY") ?? "";
  const authorization = req.headers.get("authorization") ?? "";
  return Boolean(serviceKey) && authorization === `Bearer ${serviceKey}`;
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

async function fetchWithRetry(
  input: string,
  init: RequestInit,
  attempts = 3,
): Promise<Response> {
  let lastError: unknown;

  for (let attempt = 1; attempt <= attempts; attempt += 1) {
    try {
      const response = await fetch(input, {
        ...init,
        signal: init.signal ?? AbortSignal.timeout(20_000),
      });
      const transient = response.status === 408 || response.status === 429 || response.status >= 500;
      if (!transient) {
        return response;
      }
      if (attempt === attempts) {
        return response;
      }

      const retryAfter = Number(response.headers.get("retry-after"));
      const delay = Number.isFinite(retryAfter) && retryAfter > 0
        ? retryAfter * 1000
        : 500 * 2 ** (attempt - 1);
      await sleep(Math.min(delay, 10_000));
    } catch (error) {
      lastError = error;
      if (attempt === attempts) break;
      await sleep(Math.min(500 * 2 ** (attempt - 1), 10_000));
    }
  }

  throw lastError instanceof Error ? lastError : new Error(String(lastError));
}

async function getToken(): Promise<string> {
  if (tokenCache.token && tokenCache.expiresAt > Date.now() + 60_000) {
    return tokenCache.token;
  }

  const clientId = Deno.env.get("CDSE_CLIENT_ID");
  const clientSecret = Deno.env.get("CDSE_CLIENT_SECRET");
  if (!clientId || !clientSecret) {
    throw new Error("CDSE_CLIENT_ID / CDSE_CLIENT_SECRET are not configured");
  }

  const body = new URLSearchParams({
    grant_type: "client_credentials",
    client_id: clientId,
    client_secret: clientSecret,
  });

  const response = await fetchWithRetry(CDSE_TOKEN_URL, {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body,
  });

  if (!response.ok) {
    throw new Error(`CDSE token ${response.status}: ${(await response.text()).slice(0, 300)}`);
  }

  const payload = await response.json() as { access_token?: string; expires_in?: number };
  if (!payload.access_token) {
    throw new Error("CDSE token response has no access_token");
  }

  const ttl = Math.max(60, Number(payload.expires_in ?? 3600) - 60);
  tokenCache = {
    token: payload.access_token,
    expiresAt: Date.now() + ttl * 1000,
  };
  return tokenCache.token;
}

function seriesRows(watch: WatchRow, metric: WatchMetricRow, points: SeriesPoint[]) {
  return points.map((point) => ({
    watch_id: watch.id,
    metric_id: metric.id,
    from_ts: point.from,
    to_ts: point.to,
    mean_value: point.mean,
    min_value: point.min,
    max_value: point.max,
    stdev: point.stdev,
    p10: point.p10,
    p50: point.p50,
    p90: point.p90,
    sample_count: point.samples,
  }));
}

async function closeRun(
  supabase: SupabaseClient,
  runId: number,
  startedAt: Date,
  status: "ok" | "partial" | "error" | "skipped",
  summaries: MetricSummary[],
  intervalCount: number,
  errorMessage: string | null,
): Promise<void> {
  const { error } = await supabase
    .from("watch_runs")
    .update({
      status,
      finished_at: new Date().toISOString(),
      duration_ms: Date.now() - startedAt.getTime(),
      error_message: errorMessage,
      payload: {
        metrics: summaries,
        intervals: intervalCount,
      },
    })
    .eq("id", runId);

  if (error) {
    console.error("watch_runs update failed", runId, error.message);
  }
}

async function scheduleNext(
  supabase: SupabaseClient,
  watch: WatchRow,
  errorMessage: string | null,
): Promise<void> {
  let delay = 86_400_000;
  try {
    delay = durationToMs(watch.cadence);
  } catch (error) {
    console.error("invalid cadence", watch.slug, message(error));
  }

  const { error } = await supabase
    .from("watches")
    .update({
      last_run_at: new Date().toISOString(),
      next_run_at: new Date(Date.now() + delay).toISOString(),
      last_error: errorMessage,
    })
    .eq("id", watch.id);

  if (error) {
    console.error("watches update failed", watch.slug, error.message);
  }
}

async function hmacHex(secret: string, body: string): Promise<string> {
  const key = await crypto.subtle.importKey(
    "raw",
    new TextEncoder().encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const signature = await crypto.subtle.sign("HMAC", key, new TextEncoder().encode(body));
  return [...new Uint8Array(signature)].map((byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function deliverWebhook(watch: WatchRow, result: WatchResult, rawURL: string): Promise<void> {
  if (!rawURL) return;

  let target: URL;
  try {
    target = new URL(rawURL);
  } catch {
    console.error("webhook: invalid URL", watch.slug);
    return;
  }
  if (target.protocol !== "https:" || isPrivateWebhookHost(target.hostname)) {
    console.error("webhook: refusing non-public or non-HTTPS URL", watch.slug, target.hostname);
    return;
  }

  const payload = {
    event: result.alert ? "watch.alert" : "watch.run",
    watch: { id: watch.id, slug: watch.slug },
    status: result.status,
    metrics: result.metrics,
    intervals: result.intervals,
    alert: Boolean(result.alert),
    details: result.details ?? [],
    sent_at: new Date().toISOString(),
  };
  const body = JSON.stringify(payload);
  const headers: Record<string, string> = {
    "content-type": "application/json",
    "user-agent": "earthwatch/1",
  };
  const secret = Deno.env.get("EARTHWATCH_WEBHOOK_SECRET");
  if (secret) {
    headers["x-earthwatch-signature"] = "sha256=" + await hmacHex(secret, body);
    headers["x-earthwatch-event"] = payload.event;
  }

  for (let attempt = 1; attempt <= 3; attempt += 1) {
    try {
      const response = await fetch(target, {
        method: "POST",
        headers,
        body,
        signal: AbortSignal.timeout(10_000),
      });
      if (response.ok) return;
      if (response.status !== 429 && response.status < 500) {
        console.error("webhook: rejected", watch.slug, response.status);
        return;
      }
    } catch (error) {
      console.error("webhook: attempt failed", watch.slug, attempt, message(error));
    }
    if (attempt < 3) await sleep(500 * 2 ** (attempt - 1));
  }
  console.error("webhook: delivery failed", watch.slug);
}

async function runWatch(supabase: SupabaseClient, watch: WatchRow): Promise<WatchResult> {
  const startedAt = new Date();

  const { data: run, error: runError } = await supabase
    .from("watch_runs")
    .insert({
      watch_id: watch.id,
      status: "running",
      started_at: startedAt.toISOString(),
    })
    .select("id")
    .single();

  if (runError || !run) {
    const reason = runError?.message ?? "could not create watch_runs row";
    await supabase.from("watches").update({ last_error: reason }).eq("id", watch.id);
    throw new Error(reason);
  }

  const runId = (run as { id: number }).id;

  const { data: hook, error: hookError } = await supabase
    .from("watch_hooks")
    .select("webhook_url, alert_change_percent")
    .eq("watch_id", watch.id)
    .maybeSingle();
  if (hookError) {
    console.error("watch_hooks read failed", watch.slug, hookError.message);
  }
  const hookURL = (hook as { webhook_url?: string } | null)?.webhook_url ?? "";
  const alertThreshold = Number((hook as { alert_change_percent?: number } | null)?.alert_change_percent ?? 0);

  const { data: metricData, error: metricError } = await supabase
    .from("watch_metrics")
    .select("*")
    .eq("watch_id", watch.id)
    .order("observation", { ascending: true });

  if (metricError) {
    const reason = `metrics: ${metricError.message}`;
    await closeRun(supabase, runId, startedAt, "error", [], 0, reason);
    await scheduleNext(supabase, watch, reason);
    const result: WatchResult = { watch: watch.slug, status: "error", metrics: 0, intervals: 0, error: reason };
    await deliverWebhook(watch, result, hookURL);
    return result;
  }

  const metrics = (metricData ?? []) as WatchMetricRow[];
  if (metrics.length === 0) {
    const reason = "no metrics configured";
    await closeRun(supabase, runId, startedAt, "skipped", [], 0, reason);
    await scheduleNext(supabase, watch, reason);
    const result: WatchResult = { watch: watch.slug, status: "skipped", metrics: 0, intervals: 0, error: reason };
    await deliverWebhook(watch, result, hookURL);
    return result;
  }

  const summaries: MetricSummary[] = [];
  const errors: string[] = [];
  let intervalCount = 0;

  for (const metric of metrics) {
    const plan = metric.plan as Plan;
    const planError = validatePlan(plan);
    if (planError) {
      errors.push(`${metric.observation}: ${planError}`);
      summaries.push({
        metric_id: metric.id,
        observation: metric.observation,
        index: plan?.index ?? plan?.title ?? null,
        intervals: 0,
        latest_mean: null,
        error: planError,
      });
      continue;
    }

    try {
      const bbox = Array.isArray(plan.bbox) && plan.bbox.length === 4 ? plan.bbox : watch.bbox;
      const windowLabel = watch.window_label || plan.window;
      const interval = plan.interval || metric.aggregation_interval || "P10D";
      const resolution = plan.resolution_m || metric.resolution_m || 10;
      const to = new Date();
      const from = new Date(to.getTime() - durationToMs(windowLabel));

      const request = buildStatisticsRequest(
        {
          ...plan,
          processing_collection: plan.processing_collection || plan.collection,
        },
        {
          bbox,
          from: from.toISOString(),
          to: to.toISOString(),
          interval,
          resolutionM: resolution,
        },
      );

      const token = await getToken();
      const response = await fetchWithRetry(CDSE_STATISTICS_URL, {
        method: "POST",
        headers: {
          "content-type": "application/json",
          authorization: `Bearer ${token}`,
        },
        body: JSON.stringify(request),
      });

      if (!response.ok) {
        const detail = (await response.text()).slice(0, 500);
        throw new Error(`CDSE ${response.status}: ${detail}`);
      }

      const payload = await response.json();
      const points = normalizeStatistics(payload, plan.output_id);
      if (points.length > 0) {
        const { error: upsertError } = await supabase
          .from("watch_series")
          .upsert(seriesRows(watch, metric, points), {
            onConflict: "metric_id,from_ts",
          });
        if (upsertError) {
          throw new Error(`series upsert: ${upsertError.message}`);
        }
      }

      const latest = points.length > 0 ? points[points.length - 1] : null;
      const previous = points.length >= 2 ? points[points.length - 2] : null;
      const change = changePercent(latest?.mean ?? null, previous?.mean ?? null);
      const alert = alertThreshold > 0 && change !== null && Math.abs(change) >= alertThreshold;
      intervalCount += points.length;
      summaries.push({
        metric_id: metric.id,
        observation: metric.observation,
        index: plan.index ?? plan.title ?? plan.output_id,
        intervals: points.length,
        latest_mean: latest?.mean ?? null,
        previous_mean: previous?.mean ?? null,
        change_percent: change,
        alert,
      });
    } catch (error) {
      const reason = message(error);
      console.error("metric failed", watch.slug, metric.observation, reason);
      errors.push(`${metric.observation}: ${reason}`);
      summaries.push({
        metric_id: metric.id,
        observation: metric.observation,
        index: plan.index ?? plan.title ?? null,
        intervals: 0,
        latest_mean: null,
        previous_mean: null,
        change_percent: null,
        alert: false,
        error: reason,
      });
    }
  }

  const failed = summaries.filter((summary) => summary.error).length;
  const succeeded = summaries.length - failed;
  const status = failed === 0 ? "ok" : succeeded === 0 ? "error" : "partial";
  const errorMessage = errors.length > 0 ? errors.join(" | ").slice(0, 2000) : null;

  await closeRun(supabase, runId, startedAt, status, summaries, intervalCount, errorMessage);
  await scheduleNext(supabase, watch, errorMessage);

  const result: WatchResult = {
    watch: watch.slug,
    status,
    metrics: summaries.length,
    intervals: intervalCount,
    alert: summaries.some((summary) => summary.alert),
    details: summaries,
    error: errorMessage ?? undefined,
  };
  await deliverWebhook(watch, result, hookURL);
  return result;
}

Deno.serve(async (req) => {
  if (req.method !== "POST") {
    return json({ error: "POST required" }, 405);
  }

  try {
    const url = new URL(req.url);
    let body: { mode?: string; batch_size?: number; slug?: string } = {};
    if ((req.headers.get("content-type") ?? "").includes("application/json")) {
      try {
        body = await req.json();
      } catch {
        // An empty or malformed body is fine; defaults apply.
      }
    }

    const supabaseUrl = Deno.env.get("SUPABASE_URL");
    const serviceKey = Deno.env.get("SUPABASE_SERVICE_ROLE_KEY");
    const anonKey = Deno.env.get("SUPABASE_ANON_KEY");
    if (!supabaseUrl || !serviceKey) {
      return json({ error: "SUPABASE_URL / SUPABASE_SERVICE_ROLE_KEY are not configured" }, 500);
    }

    const supabase: SupabaseClient = createClient(supabaseUrl, serviceKey, {
      auth: { persistSession: false },
    });

    if (!authorized(req)) {
      const authorization = req.headers.get("authorization") ?? "";
      if (!anonKey || !authorization.toLowerCase().startsWith("bearer ")) {
        return json({ error: "unauthorized" }, 401);
      }

      const mode = body.mode ?? url.searchParams.get("mode") ?? "run-watch";
      if (mode !== "run-watch") {
        return json({ error: "unauthorized" }, 401);
      }
      const slug = (body.slug ?? url.searchParams.get("slug") ?? "").trim();
      if (!slug) {
        return json({ error: "slug is required" }, 400);
      }

      const userClient: SupabaseClient = createClient(supabaseUrl, anonKey, {
        global: { headers: { Authorization: authorization } },
        auth: { persistSession: false },
      });
      const { data: userData, error: userError } = await userClient.auth.getUser();
      const userId = userData?.user?.id;
      if (userError || !userId) {
        return json({ error: "invalid session" }, 401);
      }

      const { data: owned, error: watchError } = await userClient
        .from("watches")
        .select("*")
        .eq("slug", slug)
        .maybeSingle();
      if (watchError) {
        throw new Error(`watch: ${watchError.message}`);
      }
      if (!owned) {
        return json({ error: `watch ${slug} not found` }, 404);
      }

      const { data: workspace, error: workspaceError } = await userClient
        .from("workspaces")
        .select("id")
        .eq("id", owned.workspace_id)
        .eq("owner_id", userId)
        .maybeSingle();
      if (workspaceError) {
        throw new Error(`workspace: ${workspaceError.message}`);
      }
      if (!workspace) {
        return json({ error: "only the workspace owner can run this watch" }, 403);
      }

      // Lease the watch so the cron runner does not claim it while this manual
      // run is in flight. runWatch replaces the lease with the real cadence.
      await supabase
        .from("watches")
        .update({ next_run_at: new Date(Date.now() + 10 * 60_000).toISOString() })
        .eq("id", owned.id);

      const result = await runWatch(supabase, owned as WatchRow);
      return json({ mode: "run-watch", results: [result] });
    }

    const mode = body.mode ?? url.searchParams.get("mode") ?? "run";
    if (mode !== "run" && mode !== "maintenance") {
      return json({ error: "mode must be run or maintenance" }, 400);
    }

    const rawBatch = Number(body.batch_size ?? url.searchParams.get("batch_size") ?? DEFAULT_BATCH);
    const batchSize = Math.min(
      Math.max(Number.isFinite(rawBatch) ? Math.trunc(rawBatch) : DEFAULT_BATCH, 1),
      MAX_BATCH,
    );

    if (mode === "maintenance") {
      const { data: expired, error: expireError } = await supabase
        .rpc("earthwatch_expire_watches");
      if (expireError) {
        throw new Error(`expire: ${expireError.message}`);
      }

      const { data: purged, error: purgeError } = await supabase
        .rpc("earthwatch_purge_expired_watches");
      if (purgeError) {
        throw new Error(`purge: ${purgeError.message}`);
      }

      return json({ mode, expired: expired ?? 0, purged: purged ?? 0 });
    }

    const { data: expired, error: expireError } = await supabase
      .rpc("earthwatch_expire_watches");
    if (expireError) {
      console.error("expire failed", expireError.message);
    }

    const { data: claimed, error: claimError } = await supabase
      .rpc("earthwatch_claim_due_watches", { p_batch_size: batchSize });
    if (claimError) {
      throw new Error(`claim: ${claimError.message}`);
    }

    const watches = (claimed ?? []) as WatchRow[];
    const results: WatchResult[] = [];

    for (const watch of watches) {
      try {
        results.push(await runWatch(supabase, watch));
      } catch (error) {
        const reason = message(error);
        console.error("watch failed", watch.slug, reason);
        await supabase.from("watches").update({ last_error: reason }).eq("id", watch.id);
        results.push({
          watch: watch.slug,
          status: "error",
          metrics: 0,
          intervals: 0,
          error: reason,
        });
      }
    }

    return json({
      mode,
      claimed: watches.length,
      expired: expired ?? 0,
      results,
    });
  } catch (error) {
    console.error("run-watches failed", message(error));
    return json({ error: message(error) }, 500);
  }
});
