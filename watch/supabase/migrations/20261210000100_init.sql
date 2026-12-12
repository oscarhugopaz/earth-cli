-- Earthwatch · Supabase blueprint
--
-- This migration is applied to the user's own Supabase project by
-- `earth watch init` (Phase 3). The manual path is:
--
--   supabase link --project-ref <ref>
--   supabase db push
--
-- There is no central Earthwatch database. Every user owns their project,
-- their rows, and their data. The CLI resolves observations into portable
-- plans; the Edge Function executes those plans (Phase 2).

-- ---------------------------------------------------------------------------
-- Enums
-- ---------------------------------------------------------------------------

create type public.watch_visibility as enum ('public', 'unlisted', 'private');
create type public.watch_status as enum ('active', 'paused', 'expired', 'error');
create type public.run_status as enum ('queued', 'running', 'ok', 'partial', 'error', 'skipped');

-- ---------------------------------------------------------------------------
-- Profiles
-- ---------------------------------------------------------------------------

create table public.profiles (
  id uuid primary key references auth.users (id) on delete cascade,
  handle text not null unique check (handle ~ '^[a-z0-9][a-z0-9-]{1,30}$'),
  display_name text,
  avatar_url text,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

comment on table public.profiles is 'Public identity for a CLI user. One row per auth.users row.';
comment on column public.profiles.handle is 'Public handle used by /u/:handle. Lowercase, DNS-friendly.';

-- ---------------------------------------------------------------------------
-- Workspaces
-- ---------------------------------------------------------------------------

create table public.workspaces (
  id uuid primary key default gen_random_uuid(),
  owner_id uuid not null references auth.users (id) on delete cascade,
  handle text not null unique check (handle ~ '^[a-z0-9][a-z0-9-]{1,30}$'),
  display_name text,
  theme jsonb not null default '{}'::jsonb check (jsonb_typeof(theme) = 'object'),
  default_view text not null default 'single'
    check (default_view in ('single', 'portfolio', 'embed')),
  custom_domain text unique,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

comment on table public.workspaces is 'A user-owned viewer configuration. The viewer is a static build deployed by the CLI.';
comment on column public.workspaces.default_view is 'single | portfolio | embed. A setting, not a deployment.';
comment on column public.workspaces.custom_domain is 'Optional CNAME that points to the user viewer deployment.';

-- ---------------------------------------------------------------------------
-- Watches
-- ---------------------------------------------------------------------------

create table public.watches (
  id uuid primary key default gen_random_uuid(),
  workspace_id uuid not null references public.workspaces (id) on delete cascade,
  slug text not null unique check (slug ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
  title text,
  description text,
  status public.watch_status not null default 'active',
  visibility public.watch_visibility not null default 'unlisted',
  share_token text not null unique default replace(gen_random_uuid()::text, '-', ''),
  bbox double precision[] not null
    check (array_length(bbox, 1) = 4)
    check (bbox[1] is not null and bbox[2] is not null and bbox[3] is not null and bbox[4] is not null)
    check (bbox[1] >= -180 and bbox[1] <= 180)
    check (bbox[2] >= -90 and bbox[2] <= 90)
    check (bbox[3] >= -180 and bbox[3] <= 180)
    check (bbox[4] >= -90 and bbox[4] <= 90)
    check (bbox[1] < bbox[3] and bbox[2] < bbox[4]),
  window_label text not null check (window_label ~ '^[0-9]+(h|d|w)$'),
  cadence text not null check (cadence ~ '^[0-9]+(h|d|w)$'),
  ttl text not null check (ttl ~ '^[0-9]+(h|d|w)$'),
  metadata jsonb not null default '{}'::jsonb check (jsonb_typeof(metadata) = 'object'),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  expires_at timestamptz not null,
  next_run_at timestamptz not null default now(),
  last_run_at timestamptz,
  last_error text,
  check (expires_at > created_at)
);

comment on table public.watches is 'An ephemeral Earth observation. One row per watch.';
comment on column public.watches.window_label is 'Rolling history, e.g. 90d. Exposed as "window" in the API.';
comment on column public.watches.cadence is 'Run cadence, e.g. 24h. Exposed as "every" in the API.';
comment on column public.watches.share_token is 'Capability token for unlisted watches. Rotate to revoke.';
comment on column public.watches.next_run_at is 'Lease time for the Edge Function; also the next scheduled run.';

-- ---------------------------------------------------------------------------
-- Watch metrics
-- ---------------------------------------------------------------------------

create table public.watch_metrics (
  id uuid primary key default gen_random_uuid(),
  watch_id uuid not null references public.watches (id) on delete cascade,
  observation text not null,
  index_name text,
  resolution_m double precision check (resolution_m is null or resolution_m > 0),
  aggregation_interval text,
  plan jsonb not null check (jsonb_typeof(plan) = 'object'),
  created_at timestamptz not null default now(),
  unique (id, watch_id)
);

create unique index watch_metrics_unique
  on public.watch_metrics (watch_id, observation, coalesce(index_name, ''));

comment on table public.watch_metrics is 'One semantic observation inside a watch. The plan is resolved by earth-cli.';
comment on column public.watch_metrics.index_name is 'Optional spectral index override, e.g. ndvi.';
comment on column public.watch_metrics.aggregation_interval is 'ISO8601 aggregation interval, e.g. P10D. Exposed as "interval".';
comment on column public.watch_metrics.plan is 'Portable resolved plan executed by the Edge Function. See watch/plan.md.';

-- ---------------------------------------------------------------------------
-- Watch runs
-- ---------------------------------------------------------------------------

create table public.watch_runs (
  id bigint generated always as identity primary key,
  watch_id uuid not null references public.watches (id) on delete cascade,
  status public.run_status not null default 'queued',
  started_at timestamptz not null default now(),
  finished_at timestamptz,
  duration_ms integer,
  scenes integer,
  mean_cloud_cover double precision,
  error_message text,
  payload jsonb,
  created_at timestamptz not null default now()
);

comment on table public.watch_runs is 'Audit log of runner executions. Written by the service role only.';

-- ---------------------------------------------------------------------------
-- Watch series
-- ---------------------------------------------------------------------------

create table public.watch_series (
  watch_id uuid not null,
  metric_id uuid not null,
  from_ts timestamptz not null,
  to_ts timestamptz not null,
  mean_value double precision,
  min_value double precision,
  max_value double precision,
  stdev double precision,
  p10 double precision,
  p50 double precision,
  p90 double precision,
  sample_count bigint,
  updated_at timestamptz not null default now(),
  primary key (metric_id, from_ts),
  check (to_ts > from_ts),
  constraint watch_series_metric_watch_fk
    foreign key (metric_id, watch_id)
    references public.watch_metrics (id, watch_id)
    on delete cascade
);

comment on table public.watch_series is 'Upserted aggregation intervals. Written by the service role only.';

-- ---------------------------------------------------------------------------
-- Indexes
-- ---------------------------------------------------------------------------

create index watches_workspace_idx on public.watches (workspace_id);
create index watches_due_idx on public.watches (next_run_at) where status = 'active';
create index watches_visibility_idx on public.watches (visibility);
create index watch_metrics_watch_idx on public.watch_metrics (watch_id);
create index watch_runs_watch_started_idx on public.watch_runs (watch_id, started_at desc);
create index watch_runs_status_idx on public.watch_runs (status);
create index watch_series_watch_from_idx on public.watch_series (watch_id, from_ts);

-- ---------------------------------------------------------------------------
-- Timestamps
-- ---------------------------------------------------------------------------

create or replace function public.earthwatch_set_updated_at()
returns trigger
language plpgsql
as $$
begin
  new.updated_at = now();
  return new;
end;
$$;

create trigger earthwatch_profiles_set_updated_at
before update on public.profiles
for each row execute function public.earthwatch_set_updated_at();

create trigger earthwatch_workspaces_set_updated_at
before update on public.workspaces
for each row execute function public.earthwatch_set_updated_at();

create trigger earthwatch_watches_set_updated_at
before update on public.watches
for each row execute function public.earthwatch_set_updated_at();

create trigger earthwatch_watch_series_set_updated_at
before update on public.watch_series
for each row execute function public.earthwatch_set_updated_at();

-- ---------------------------------------------------------------------------
-- Profile bootstrap
-- ---------------------------------------------------------------------------

create or replace function public.earthwatch_handle_new_user()
returns trigger
language plpgsql
security definer
set search_path = public
as $$
declare
  generated_handle text;
begin
  generated_handle := 'user-' || left(replace(new.id::text, '-', ''), 12);
  insert into public.profiles (id, handle, display_name)
  values (
    new.id,
    generated_handle,
    coalesce(new.raw_user_meta_data ->> 'full_name', new.email)
  )
  on conflict (id) do nothing;
  return new;
end;
$$;

create trigger earthwatch_on_auth_user_created
after insert on auth.users
for each row execute function public.earthwatch_handle_new_user();

-- ---------------------------------------------------------------------------
-- Quotas
-- ---------------------------------------------------------------------------

create or replace function public.earthwatch_enforce_watch_limits()
returns trigger
language plpgsql
security definer
set search_path = public
as $$
declare
  active_count integer;
begin
  if new.expires_at <= now() then
    raise exception 'expires_at must be in the future';
  end if;

  if new.expires_at > now() + interval '90 days' then
    raise exception 'ttl cannot exceed 90 days';
  end if;

  -- Serialize inserts per workspace so two concurrent creates cannot exceed
  -- the quota. The watch row itself is still cheap to insert.
  perform pg_advisory_xact_lock(hashtextextended(new.workspace_id::text, 0));

  select count(*)
  into active_count
  from public.watches
  where workspace_id = new.workspace_id
    and status = 'active';

  if active_count >= 10 then
    raise exception 'workspace watch limit reached (10 active watches)';
  end if;

  return new;
end;
$$;

create trigger earthwatch_watches_enforce_limits
before insert on public.watches
for each row execute function public.earthwatch_enforce_watch_limits();

create or replace function public.earthwatch_enforce_metric_limit()
returns trigger
language plpgsql
security definer
set search_path = public
as $$
declare
  metric_count integer;
begin
  perform pg_advisory_xact_lock(hashtextextended(new.watch_id::text, 0));

  select count(*)
  into metric_count
  from public.watch_metrics
  where watch_id = new.watch_id;

  if metric_count >= 3 then
    raise exception 'watch metric limit reached (3 metrics)';
  end if;

  return new;
end;
$$;

create trigger earthwatch_watch_metrics_enforce_limit
before insert on public.watch_metrics
for each row execute function public.earthwatch_enforce_metric_limit();

-- ---------------------------------------------------------------------------
-- Access helpers (security definer, boolean only)
-- ---------------------------------------------------------------------------

create or replace function public.earthwatch_can_read_watch(p_watch_id uuid)
returns boolean
language sql
security definer
stable
set search_path = public
as $$
  select exists (
    select 1
    from public.watches w
    join public.workspaces ws on ws.id = w.workspace_id
    where w.id = p_watch_id
      and (w.visibility = 'public' or ws.owner_id = auth.uid())
  );
$$;

create or replace function public.earthwatch_can_write_watch(p_watch_id uuid)
returns boolean
language sql
security definer
stable
set search_path = public
as $$
  select exists (
    select 1
    from public.watches w
    join public.workspaces ws on ws.id = w.workspace_id
    where w.id = p_watch_id
      and ws.owner_id = auth.uid()
  );
$$;

create or replace function public.earthwatch_can_write_workspace(p_workspace_id uuid)
returns boolean
language sql
security definer
stable
set search_path = public
as $$
  select exists (
    select 1
    from public.workspaces
    where id = p_workspace_id
      and owner_id = auth.uid()
  );
$$;

-- ---------------------------------------------------------------------------
-- Lifecycle
-- ---------------------------------------------------------------------------

create or replace function public.earthwatch_expire_watches()
returns integer
language plpgsql
security definer
set search_path = public
as $$
declare
  affected integer;
begin
  update public.watches
  set status = 'expired'
  where status in ('active', 'paused')
    and expires_at <= now();

  get diagnostics affected = row_count;
  return affected;
end;
$$;

create or replace function public.earthwatch_purge_expired_watches(p_grace interval default interval '7 days')
returns integer
language plpgsql
security definer
set search_path = public
as $$
declare
  affected integer;
begin
  delete from public.watches
  where status = 'expired'
    and expires_at < now() - p_grace;

  get diagnostics affected = row_count;
  return affected;
end;
$$;

-- The Edge Function claims work by pushing next_run_at into the future. If the
-- invocation dies, the lease expires and the next tick retries. There is no
-- separate "running" state to get stuck in.
create or replace function public.earthwatch_claim_due_watches(p_batch_size integer default 10)
returns setof public.watches
language plpgsql
security definer
set search_path = public
as $$
begin
  return query
  with due as (
    select id
    from public.watches
    where status = 'active'
      and next_run_at <= now()
      and expires_at > now()
    order by next_run_at
    limit greatest(1, least(p_batch_size, 50))
    for update skip locked
  )
  update public.watches w
  set next_run_at = now() + interval '10 minutes',
      last_error = null
  from due
  where w.id = due.id
  returning w.*;
end;
$$;

-- ---------------------------------------------------------------------------
-- Share-token RPC
-- ---------------------------------------------------------------------------

create or replace function public.earthwatch_get_watch_by_share_token(p_token text)
returns jsonb
language sql
security definer
stable
set search_path = public
as $$
  select jsonb_build_object(
    'watch', jsonb_build_object(
      'id', w.id,
      'slug', w.slug,
      'title', w.title,
      'description', w.description,
      'status', w.status,
      'visibility', w.visibility,
      'bbox', w.bbox,
      'window', w.window_label,
      'every', w.cadence,
      'ttl', w.ttl,
      'created_at', w.created_at,
      'expires_at', w.expires_at,
      'last_run_at', w.last_run_at,
      'next_run_at', w.next_run_at
    ),
    'metrics', coalesce((
      select jsonb_agg(jsonb_build_object(
        'id', m.id,
        'observation', m.observation,
        'index', m.index_name,
        'resolution_m', m.resolution_m,
        'interval', m.aggregation_interval
      ) order by m.observation)
      from public.watch_metrics m
      where m.watch_id = w.id
    ), '[]'::jsonb),
    'series', coalesce((
      select jsonb_agg(jsonb_build_object(
        'metric_id', s.metric_id,
        'from', s.from_ts,
        'to', s.to_ts,
        'mean', s.mean_value,
        'min', s.min_value,
        'max', s.max_value,
        'stdev', s.stdev,
        'p10', s.p10,
        'p50', s.p50,
        'p90', s.p90,
        'samples', s.sample_count
      ) order by s.from_ts)
      from public.watch_series s
      where s.watch_id = w.id
    ), '[]'::jsonb)
  )
  from public.watches w
  where w.share_token = p_token
  limit 1;
$$;

-- ---------------------------------------------------------------------------
-- Row-level security
-- ---------------------------------------------------------------------------

alter table public.profiles enable row level security;
alter table public.workspaces enable row level security;
alter table public.watches enable row level security;
alter table public.watch_metrics enable row level security;
alter table public.watch_runs enable row level security;
alter table public.watch_series enable row level security;

-- Profiles: public handles, owner writes.
create policy profiles_read on public.profiles
  for select to anon, authenticated
  using (true);

create policy profiles_insert_self on public.profiles
  for insert to authenticated
  with check (id = auth.uid());

create policy profiles_update_self on public.profiles
  for update to authenticated
  using (id = auth.uid())
  with check (id = auth.uid());

create policy profiles_delete_self on public.profiles
  for delete to authenticated
  using (id = auth.uid());

-- Workspaces: public viewer configuration, owner writes.
create policy workspaces_read on public.workspaces
  for select to anon, authenticated
  using (true);

create policy workspaces_insert_self on public.workspaces
  for insert to authenticated
  with check (owner_id = auth.uid());

create policy workspaces_update_self on public.workspaces
  for update to authenticated
  using (owner_id = auth.uid())
  with check (owner_id = auth.uid());

create policy workspaces_delete_self on public.workspaces
  for delete to authenticated
  using (owner_id = auth.uid());

-- Watches: owner writes, public reads, unlisted via RPC token.
create policy watches_owner_read on public.watches
  for select to authenticated
  using (public.earthwatch_can_write_workspace(workspace_id));

create policy watches_public_read on public.watches
  for select to anon, authenticated
  using (visibility = 'public');

create policy watches_owner_insert on public.watches
  for insert to authenticated
  with check (public.earthwatch_can_write_workspace(workspace_id));

create policy watches_owner_update on public.watches
  for update to authenticated
  using (public.earthwatch_can_write_workspace(workspace_id))
  with check (public.earthwatch_can_write_workspace(workspace_id));

create policy watches_owner_delete on public.watches
  for delete to authenticated
  using (public.earthwatch_can_write_workspace(workspace_id));

-- Metrics: readable with the parent watch, writable by the owner.
create policy watch_metrics_read on public.watch_metrics
  for select to anon, authenticated
  using (public.earthwatch_can_read_watch(watch_id));

create policy watch_metrics_owner_insert on public.watch_metrics
  for insert to authenticated
  with check (public.earthwatch_can_write_watch(watch_id));

create policy watch_metrics_owner_update on public.watch_metrics
  for update to authenticated
  using (public.earthwatch_can_write_watch(watch_id))
  with check (public.earthwatch_can_write_watch(watch_id));

create policy watch_metrics_owner_delete on public.watch_metrics
  for delete to authenticated
  using (public.earthwatch_can_write_watch(watch_id));

-- Runs and series: read-only for clients. The service role writes them.
create policy watch_runs_read on public.watch_runs
  for select to anon, authenticated
  using (public.earthwatch_can_read_watch(watch_id));

create policy watch_series_read on public.watch_series
  for select to anon, authenticated
  using (public.earthwatch_can_read_watch(watch_id));

-- ---------------------------------------------------------------------------
-- Grants
-- ---------------------------------------------------------------------------

grant usage on schema public to anon, authenticated, service_role;

grant select on public.profiles, public.workspaces, public.watches,
  public.watch_metrics, public.watch_runs, public.watch_series
  to anon, authenticated;

grant insert, update, delete on public.profiles, public.workspaces,
  public.watches, public.watch_metrics
  to authenticated;

grant all on public.profiles, public.workspaces, public.watches,
  public.watch_metrics, public.watch_runs, public.watch_series
  to service_role;

grant usage, select on all sequences in schema public to service_role;

grant execute on function public.earthwatch_can_read_watch(uuid) to anon, authenticated;
grant execute on function public.earthwatch_can_write_watch(uuid) to authenticated;
grant execute on function public.earthwatch_can_write_workspace(uuid) to authenticated;
grant execute on function public.earthwatch_get_watch_by_share_token(text) to anon, authenticated;

revoke all on function public.earthwatch_claim_due_watches(integer) from public, anon, authenticated;
grant execute on function public.earthwatch_claim_due_watches(integer) to service_role;

revoke all on function public.earthwatch_expire_watches() from public, anon, authenticated;
grant execute on function public.earthwatch_expire_watches() to service_role;

revoke all on function public.earthwatch_purge_expired_watches(interval) from public, anon, authenticated;
grant execute on function public.earthwatch_purge_expired_watches(interval) to service_role;

-- Trigger functions are not callable by clients.
revoke all on function public.earthwatch_set_updated_at() from public, anon, authenticated;
revoke all on function public.earthwatch_handle_new_user() from public, anon, authenticated;
revoke all on function public.earthwatch_enforce_watch_limits() from public, anon, authenticated;
revoke all on function public.earthwatch_enforce_metric_limit() from public, anon, authenticated;

-- ---------------------------------------------------------------------------
-- Migration ledger
-- ---------------------------------------------------------------------------

create table if not exists public.earthwatch_migrations (
  name text primary key,
  applied_at timestamptz not null default now()
);

insert into public.earthwatch_migrations (name)
values ('20261210000100_init.sql')
on conflict do nothing;
