-- Earthwatch · viewer and sharing
--
-- Applied by `earth watch init` after the base schema. Existing projects get
-- this migration through the earthwatch_migrations ledger.

-- The public URL of the user's viewer, set by `earth watch viewer deploy`.
alter table public.workspaces
  add column if not exists viewer_url text;

-- The static viewer polls, but Realtime is available for viewers that opt in.
do $do$
begin
  if not exists (
    select 1
    from pg_publication_tables
    where pubname = 'supabase_realtime'
      and schemaname = 'public'
      and tablename = 'watch_series'
  ) then
    alter publication supabase_realtime add table public.watch_series;
  end if;
end
$do$;

insert into public.earthwatch_migrations (name)
values ('20261212000100_viewer.sql')
on conflict do nothing;
