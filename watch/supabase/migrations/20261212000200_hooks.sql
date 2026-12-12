-- Earthwatch · private per-watch hooks
--
-- Webhook URLs can contain capability tokens. They must never be readable by
-- public watch queries, so they live in their own owner-only table instead of
-- public.watches.metadata.

create table if not exists public.watch_hooks (
  watch_id uuid primary key references public.watches (id) on delete cascade,
  webhook_url text not null check (webhook_url ~ '^https://'),
  alert_change_percent double precision
    check (
      alert_change_percent is null
      or (alert_change_percent > 0 and alert_change_percent <= 1000)
    ),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

comment on table public.watch_hooks is 'Owner-only webhook and alert settings. Never exposed by public watch reads.';

create trigger earthwatch_watch_hooks_set_updated_at
before update on public.watch_hooks
for each row execute function public.earthwatch_set_updated_at();

alter table public.watch_hooks enable row level security;

create policy watch_hooks_owner_read on public.watch_hooks
  for select to authenticated
  using (public.earthwatch_can_write_watch(watch_id));

create policy watch_hooks_owner_insert on public.watch_hooks
  for insert to authenticated
  with check (public.earthwatch_can_write_watch(watch_id));

create policy watch_hooks_owner_update on public.watch_hooks
  for update to authenticated
  using (public.earthwatch_can_write_watch(watch_id))
  with check (public.earthwatch_can_write_watch(watch_id));

create policy watch_hooks_owner_delete on public.watch_hooks
  for delete to authenticated
  using (public.earthwatch_can_write_watch(watch_id));

grant select, insert, update, delete on public.watch_hooks to authenticated;
grant all on public.watch_hooks to service_role;

insert into public.earthwatch_migrations (name)
values ('20261212000200_hooks.sql')
on conflict do nothing;
