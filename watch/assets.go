package watch

import "embed"

// SupabaseFS is the blueprint applied by `earth watch init`: schema, RLS,
// migrations, config, and the run-watches Edge Function source. The explicit
// patterns keep generated node_modules out of the binary.
//
//go:embed supabase/config.toml
//go:embed supabase/README.md
//go:embed supabase/migrations/*.sql
//go:embed supabase/functions/run-watches/index.ts
//go:embed supabase/functions/run-watches/lib.ts
//go:embed supabase/functions/run-watches/deno.json
//go:embed supabase/functions/run-watches/deno.lock
//go:embed supabase/functions/run-watches/README.md
var SupabaseFS embed.FS

// SchemaFS contains the watch and resolved-plan JSON Schemas.
//
//go:embed schema/*.json
var SchemaFS embed.FS

// ExamplesFS contains the example watch specs and NDVI plan.
//
//go:embed examples/*.yaml
//go:embed examples/*.json
var ExamplesFS embed.FS

// ViewerFS contains the static viewer template deployed by
// `earth watch viewer deploy`.
//
//go:embed viewer/index.html
var ViewerFS embed.FS
