package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/config"
	"github.com/oscarhugopaz/earth-cli/watch"
)

type supabaseProject struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type supabaseAPIKey struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	APIKey string `json:"api_key"`
}

type schemaState struct {
	HasWatches bool `json:"has_watches"`
	HasClaim   bool `json:"has_claim"`
}

type watchMigration struct {
	Name string
	SQL  string
}

type dbQueryResult struct {
	Rows []json.RawMessage `json:"rows"`
}

type watchInitResult struct {
	ProjectRef         string   `json:"project_ref"`
	URL                string   `json:"url"`
	FunctionURL        string   `json:"function_url"`
	Schema             string   `json:"schema"`
	Migrations         []string `json:"migrations,omitempty"`
	Secrets            int      `json:"secrets"`
	RunnerSecretState  string   `json:"runner_secret"`
	WebhookSecretState string   `json:"webhook_secret"`
	Cron               []string `json:"cron"`
	Config             string   `json:"config"`
}

func newWatchInitCommand(env Environment) *cobra.Command {
	var (
		projectRef string
		printOnly  bool
		dryRun     bool
	)

	cmd := &cobra.Command{
		Use:   "init --supabase <project-ref>",
		Short: "Prepare your Supabase project for hosted watches",
		Long: `Prepare your own Supabase project for Earthwatch.

The command applies the schema, deploys the run-watches Edge Function, sets the
Copernicus and runner secrets, stores the runner secret in Vault, and creates
the pg_cron schedules. It never uses a central Earthwatch database.

The project config is saved to ~/.config/earth/watch.yaml (0600).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			configPath := watch.ConfigPath(env.LookupEnv)
			if strings.TrimSpace(projectRef) == "" {
				cfg, found, err := watch.LoadConfig(configPath)
				if err != nil {
					return apperr.Wrap(err, "read watch config")
				}
				if found {
					projectRef = cfg.Supabase.ProjectRef
				}
			}
			projectRef = strings.TrimSpace(projectRef)
			if projectRef == "" {
				return apperr.Usage("watch init requires --supabase <project-ref>")
			}

			if printOnly || dryRun {
				return printWatchInitPlan(env, projectRef, configPath)
			}
			if configPath == "" {
				return apperr.New("cannot determine the watch config path (HOME or XDG_CONFIG_HOME is required)")
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Minute)
			defer cancel()
			jsonOut, _ := cmd.Flags().GetBool("json")
			return runWatchInit(ctx, env, projectRef, configPath, jsonOut)
		},
	}

	cmd.Flags().StringVar(&projectRef, "supabase", "", "Supabase project ref")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print the SQL and commands without applying them")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "alias for --print")
	return cmd
}

func runWatchInit(ctx context.Context, env Environment, projectRef, configPath string, jsonOut bool) error {
	project, err := findSupabaseProject(ctx, projectRef)
	if err != nil {
		return err
	}
	if project.Status != "ACTIVE_HEALTHY" {
		return apperr.New("Supabase project %s is %s. Restore it at https://supabase.com/dashboard/project/%s and re-run.",
			projectRef, project.Status, projectRef)
	}

	cfg, err := config.Load(env.LookupEnv)
	if err != nil {
		return apperr.Wrap(err, "load earth config")
	}
	copernicus := cfg.Provider("copernicus")
	if strings.TrimSpace(copernicus.ClientID) == "" || strings.TrimSpace(copernicus.ClientSecret) == "" {
		return apperr.New("Copernicus credentials are missing. Set EARTH_COPERNICUS_CLIENT_ID and EARTH_COPERNICUS_CLIENT_SECRET, or configure them in the earth config.")
	}

	existing, found, err := watch.LoadConfig(configPath)
	if err != nil {
		return apperr.Wrap(err, "read watch config")
	}
	runnerSecret := ""
	webhookSecret := ""
	if found && existing.Supabase.ProjectRef == projectRef {
		runnerSecret = strings.TrimSpace(existing.RunnerSecret)
		webhookSecret = strings.TrimSpace(existing.WebhookSecret)
	}
	secretExists, err := vaultSecretExists(ctx, projectRef, "earthwatch_runner_secret")
	if err != nil {
		return err
	}
	runnerSecretState := "reused"
	if secretExists {
		// Never rotate an existing runner secret on a re-run: the function and
		// the cron read it from two different systems and a rotation would race.
		runnerSecret = ""
	} else {
		runnerSecretState = "created"
		if runnerSecret == "" {
			runnerSecret, err = generateRunnerSecret()
			if err != nil {
				return err
			}
		}
	}
	webhookExists, err := vaultSecretExists(ctx, projectRef, "earthwatch_webhook_secret")
	if err != nil {
		return err
	}
	webhookSecretState := "reused"
	if webhookExists {
		webhookSecret = ""
	} else {
		webhookSecretState = "created"
		if webhookSecret == "" {
			webhookSecret, err = generateRunnerSecret()
			if err != nil {
				return err
			}
		}
	}

	anonKey, err := fetchSupabaseAnonKey(ctx, projectRef)
	if err != nil {
		return err
	}

	state, err := fetchSchemaState(ctx, projectRef)
	if err != nil {
		return err
	}
	if !state.HasClaim && state.HasWatches {
		return apperr.New("project %s has public.watches but no earthwatch_claim_due_watches; the schema looks partial. Inspect or reset the project before re-running.", projectRef)
	}

	applied, err := ensureMigrationLedger(ctx, projectRef)
	if err != nil {
		return err
	}
	// Projects initialized before the ledger existed already have the base
	// schema. Mark it as applied instead of trying to recreate its tables.
	if state.HasWatches && !containsString(applied, baseMigrationName) {
		if err := recordMigration(ctx, projectRef, baseMigrationName); err != nil {
			return err
		}
		applied = append(applied, baseMigrationName)
	}

	pending, err := pendingWatchMigrations(applied)
	if err != nil {
		return err
	}
	appliedNow := make([]string, 0, len(pending))
	for _, migration := range pending {
		if err := applyWatchMigration(ctx, projectRef, migration); err != nil {
			return err
		}
		appliedNow = append(appliedNow, migration.Name)
	}
	schemaStatus := "up to date"
	if len(appliedNow) > 0 {
		schemaStatus = fmt.Sprintf("applied %d migration(s)", len(appliedNow))
	}

	assetsDir, err := extractSupabaseAssets()
	if err != nil {
		return err
	}
	defer os.RemoveAll(assetsDir)

	if err := deployWatchFunction(ctx, assetsDir, projectRef); err != nil {
		return err
	}

	if err := setWatchSecrets(ctx, assetsDir, projectRef, copernicus.ClientID, copernicus.ClientSecret, runnerSecret, webhookSecret); err != nil {
		return err
	}

	projectURL := "https://" + projectRef + ".supabase.co"
	if err := applyWatchCron(ctx, projectRef, projectURL, runnerSecret, webhookSecret); err != nil {
		return err
	}

	if err := watch.SaveConfig(configPath, watch.Config{
		Supabase: watch.SupabaseConfig{
			ProjectRef: projectRef,
			URL:        projectURL,
			AnonKey:    anonKey,
		},
		RunnerSecret:  runnerSecret,
		WebhookSecret: webhookSecret,
	}); err != nil {
		return apperr.Wrap(err, "save watch config")
	}

	secretCount := 2
	if runnerSecret != "" {
		secretCount++
	}
	if webhookSecret != "" {
		secretCount++
	}
	result := watchInitResult{
		ProjectRef:         projectRef,
		URL:                projectURL,
		FunctionURL:        projectURL + "/functions/v1/run-watches",
		Schema:             schemaStatus,
		Migrations:         appliedNow,
		Secrets:            secretCount,
		RunnerSecretState:  runnerSecretState,
		WebhookSecretState: webhookSecretState,
		Cron:               []string{"earthwatch-run", "earthwatch-expire", "earthwatch-purge"},
		Config:             configPath,
	}
	if jsonOut {
		encoder := json.NewEncoder(env.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}

	fmt.Fprintln(env.Stdout, "✓ project active")
	fmt.Fprintf(env.Stdout, "✓ schema %s\n", schemaStatus)
	fmt.Fprintln(env.Stdout, "✓ run-watches deployed")
	fmt.Fprintln(env.Stdout, "✓ Copernicus secrets set")
	if runnerSecretState == "created" {
		fmt.Fprintln(env.Stdout, "✓ runner secret created and stored in Vault")
	} else {
		fmt.Fprintln(env.Stdout, "✓ runner secret already configured")
	}
	if webhookSecretState == "created" {
		fmt.Fprintln(env.Stdout, "✓ webhook secret created and stored in Vault")
	} else {
		fmt.Fprintln(env.Stdout, "✓ webhook secret already configured")
	}
	fmt.Fprintln(env.Stdout, "✓ cron scheduled")
	fmt.Fprintf(env.Stdout, "  project   %s\n", projectRef)
	fmt.Fprintf(env.Stdout, "  url       %s\n", projectURL)
	fmt.Fprintf(env.Stdout, "  function  %s\n", result.FunctionURL)
	fmt.Fprintf(env.Stdout, "  config    %s\n", configPath)
	return nil
}

func printWatchInitPlan(env Environment, projectRef, configPath string) error {
	migrations, err := watchMigrations()
	if err != nil {
		return err
	}
	projectURL := "https://" + projectRef + ".supabase.co"
	cronSQL := buildWatchCronSQL(projectURL, "<generated-runner-secret>", "<generated-webhook-secret>")

	fmt.Fprintf(env.Stdout, "# earth watch init — plan for %s\n\n", projectRef)
	fmt.Fprintln(env.Stdout, "## 1. Schema")
	fmt.Fprintln(env.Stdout, "-- Applied migrations are tracked in public.earthwatch_migrations;")
	fmt.Fprintln(env.Stdout, "-- only pending files run on a re-run.")
	fmt.Fprintln(env.Stdout, "create table if not exists public.earthwatch_migrations (")
	fmt.Fprintln(env.Stdout, "  name text primary key,")
	fmt.Fprintln(env.Stdout, "  applied_at timestamptz not null default now()")
	fmt.Fprintln(env.Stdout, ");")
	for _, migration := range migrations {
		fmt.Fprintf(env.Stdout, "\n-- %s\nbegin;\n", migration.Name)
		fmt.Fprint(env.Stdout, migration.SQL)
		fmt.Fprintf(env.Stdout, "\ninsert into public.earthwatch_migrations (name) values (%s) on conflict do nothing;\ncommit;\n", quoteLiteral(migration.Name))
	}
	fmt.Fprintln(env.Stdout)
	fmt.Fprintln(env.Stdout, "## 2. Edge Function")
	fmt.Fprintf(env.Stdout, "supabase functions deploy run-watches --remote=%s --use-api --no-verify-jwt --yes\n\n", projectRef)
	fmt.Fprintln(env.Stdout, "## 3. Secrets")
	fmt.Fprintf(env.Stdout, "supabase secrets set --remote=%s --yes CDSE_CLIENT_ID=<from earth config> CDSE_CLIENT_SECRET=<from earth config> EARTHWATCH_RUNNER_SECRET=<generated-runner-secret> EARTHWATCH_WEBHOOK_SECRET=<generated-webhook-secret>\n\n", projectRef)
	fmt.Fprintln(env.Stdout, "## 4. Cron and Vault")
	fmt.Fprintln(env.Stdout, cronSQL)
	fmt.Fprintln(env.Stdout, "## 5. Local config")
	fmt.Fprintf(env.Stdout, "%s\n", configPath)
	return nil
}

const baseMigrationName = "20261210000100_init.sql"

func watchMigrations() ([]watchMigration, error) {
	entries, err := fs.ReadDir(watch.SupabaseFS, "supabase/migrations")
	if err != nil {
		return nil, apperr.Wrap(err, "read embedded migrations")
	}
	migrations := make([]watchMigration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		data, err := watch.SupabaseFS.ReadFile("supabase/migrations/" + entry.Name())
		if err != nil {
			return nil, apperr.Wrap(err, "read embedded migration")
		}
		migrations = append(migrations, watchMigration{Name: entry.Name(), SQL: string(data)})
	}
	return migrations, nil
}

func pendingWatchMigrations(applied []string) ([]watchMigration, error) {
	migrations, err := watchMigrations()
	if err != nil {
		return nil, err
	}
	pending := make([]watchMigration, 0, len(migrations))
	for _, migration := range migrations {
		if !containsString(applied, migration.Name) {
			pending = append(pending, migration)
		}
	}
	return pending, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func ensureMigrationLedger(ctx context.Context, ref string) ([]string, error) {
	sql := `create table if not exists public.earthwatch_migrations (
  name text primary key,
  applied_at timestamptz not null default now()
);
select name from public.earthwatch_migrations order by name;`
	out, err := runSupabase(ctx, "", "db", "query", "--remote="+ref, "--yes", sql)
	if err != nil {
		return nil, apperr.Wrap(err, "prepare migration ledger")
	}
	var result dbQueryResult
	if err := decodeJSON(out, &result); err != nil {
		return nil, apperr.Wrap(err, "parse migration ledger")
	}
	applied := make([]string, 0, len(result.Rows))
	for _, row := range result.Rows {
		var entry struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(row, &entry); err != nil {
			return nil, apperr.Wrap(err, "parse migration name")
		}
		if entry.Name != "" {
			applied = append(applied, entry.Name)
		}
	}
	return applied, nil
}

func recordMigration(ctx context.Context, ref, name string) error {
	sql := "insert into public.earthwatch_migrations (name) values (" + quoteLiteral(name) + ") on conflict do nothing;"
	if _, err := runSupabase(ctx, "", "db", "query", "--remote="+ref, "--yes", sql); err != nil {
		return apperr.Wrap(err, "record baseline migration")
	}
	return nil
}

func applyWatchMigration(ctx context.Context, ref string, migration watchMigration) error {
	data := "begin;\n" + migration.SQL +
		"\ninsert into public.earthwatch_migrations (name) values (" + quoteLiteral(migration.Name) + ") on conflict do nothing;\ncommit;\n"
	path, cleanup, err := writeTempFile("earthwatch-migration-*.sql", []byte(data))
	if err != nil {
		return err
	}
	defer cleanup()

	if _, err := runSupabase(ctx, "", "db", "query", "--remote="+ref, "--file", path, "--yes"); err != nil {
		return apperr.New("apply migration %s: %s", migration.Name, err)
	}
	return nil
}

func findSupabaseProject(ctx context.Context, ref string) (supabaseProject, error) {
	out, err := runSupabase(ctx, "", "projects", "list", "--output", "json")
	if err != nil {
		if isSupabaseAuthError(err) {
			return supabaseProject{}, apperr.New("Supabase CLI is not authenticated. Run `npx supabase login` or `supabase login`, then retry.")
		}
		return supabaseProject{}, apperr.Wrap(err, "list Supabase projects")
	}

	var projects []supabaseProject
	if err := decodeJSON(out, &projects); err != nil {
		var wrapper struct {
			Projects []supabaseProject `json:"projects"`
		}
		if err := decodeJSON(out, &wrapper); err != nil {
			return supabaseProject{}, apperr.Wrap(err, "parse Supabase projects")
		}
		projects = wrapper.Projects
	}

	for _, project := range projects {
		if project.Ref == ref {
			return project, nil
		}
	}
	return supabaseProject{}, apperr.New("project %s was not found. Run `supabase projects list` and check the ref.", ref)
}

func fetchSupabaseAnonKey(ctx context.Context, ref string) (string, error) {
	out, err := runSupabase(ctx, "", "projects", "api-keys", "--remote="+ref, "--output", "json")
	if err != nil {
		return "", apperr.Wrap(err, "read Supabase API keys")
	}

	var keys []supabaseAPIKey
	if err := decodeJSON(out, &keys); err != nil {
		var wrapper struct {
			Keys []supabaseAPIKey `json:"keys"`
		}
		if err := decodeJSON(out, &wrapper); err != nil {
			return "", apperr.Wrap(err, "parse Supabase API keys")
		}
		keys = wrapper.Keys
	}
	for _, key := range keys {
		if key.Name == "anon" && key.APIKey != "" {
			return key.APIKey, nil
		}
	}
	for _, key := range keys {
		if key.Type == "publishable" && key.APIKey != "" {
			return key.APIKey, nil
		}
	}
	return "", apperr.New("no anon/publishable Supabase key found for %s", ref)
}

func fetchSchemaState(ctx context.Context, ref string) (schemaState, error) {
	out, err := runSupabase(ctx, "", "db", "query", "--remote="+ref, "--read-only",
		"select to_regclass('public.watches') is not null as has_watches, to_regprocedure('public.earthwatch_claim_due_watches(integer)') is not null as has_claim;")
	if err != nil {
		return schemaState{}, apperr.Wrap(err, "inspect Supabase schema")
	}
	var result dbQueryResult
	if err := decodeJSON(out, &result); err != nil {
		return schemaState{}, apperr.Wrap(err, "parse schema state")
	}
	if len(result.Rows) == 0 {
		return schemaState{}, apperr.New("schema state query returned no rows")
	}
	var state schemaState
	if err := json.Unmarshal(result.Rows[0], &state); err != nil {
		return schemaState{}, apperr.Wrap(err, "parse schema booleans")
	}
	return state, nil
}

func extractSupabaseAssets() (string, error) {
	root, err := os.MkdirTemp("", "earthwatch-supabase-*")
	if err != nil {
		return "", apperr.Wrap(err, "create temporary directory")
	}
	cleanupOnError := func(err error) (string, error) {
		os.RemoveAll(root)
		return "", err
	}

	err = fs.WalkDir(watch.SupabaseFS, "supabase", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		target := filepath.Join(root, filepath.FromSlash(path))
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := watch.SupabaseFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return cleanupOnError(apperr.Wrap(err, "extract Supabase assets"))
	}
	return root, nil
}

func deployWatchFunction(ctx context.Context, assetsDir, ref string) error {
	return deploySupabaseFunction(ctx, assetsDir, ref, "run-watches")
}

func deploySupabaseFunction(ctx context.Context, assetsDir, ref, name string) error {
	_, err := runSupabase(ctx, assetsDir, "functions", "deploy", name,
		"--remote="+ref, "--use-api", "--no-verify-jwt", "--yes")
	if err != nil {
		return apperr.Wrap(err, "deploy %s", name)
	}
	return nil
}

func setWatchSecrets(ctx context.Context, assetsDir, ref, clientID, clientSecret, runnerSecret, webhookSecret string) error {
	args := []string{"secrets", "set", "--remote=" + ref, "--yes",
		"CDSE_CLIENT_ID=" + clientID,
		"CDSE_CLIENT_SECRET=" + clientSecret,
	}
	if runnerSecret != "" {
		args = append(args, "EARTHWATCH_RUNNER_SECRET="+runnerSecret)
	}
	if webhookSecret != "" {
		args = append(args, "EARTHWATCH_WEBHOOK_SECRET="+webhookSecret)
	}
	_, err := runSupabase(ctx, assetsDir, args...)
	if err != nil {
		return apperr.New("set Supabase secrets: %s", redact(err.Error(), clientID, clientSecret, runnerSecret, webhookSecret))
	}
	return nil
}

func applyWatchCron(ctx context.Context, ref, projectURL, runnerSecret, webhookSecret string) error {
	sql := buildWatchCronOnlySQL(projectURL)
	if runnerSecret != "" || webhookSecret != "" {
		sql = buildWatchCronSQL(projectURL, runnerSecret, webhookSecret)
	}
	path, cleanup, err := writeTempFile("earthwatch-cron-*.sql", []byte(sql))
	if err != nil {
		return err
	}
	defer cleanup()

	if _, err := runSupabase(ctx, "", "db", "query", "--remote="+ref, "--file", path, "--yes"); err != nil {
		return apperr.New("apply cron: %s", redact(err.Error(), runnerSecret, webhookSecret))
	}
	return nil
}

func buildWatchCronSQL(projectURL, runnerSecret, webhookSecret string) string {
	var builder strings.Builder
	if runnerSecret != "" {
		builder.WriteString(vaultSecretBlock("earthwatch_runner_secret", "Earthwatch runner header", runnerSecret))
	}
	if webhookSecret != "" {
		builder.WriteString(vaultSecretBlock("earthwatch_webhook_secret", "Earthwatch webhook signing", webhookSecret))
	}
	builder.WriteString(buildWatchCronOnlySQL(projectURL))
	return builder.String()
}

func vaultSecretBlock(name, description, secret string) string {
	value := quoteLiteral(secret)
	nameLiteral := quoteLiteral(name)
	descriptionLiteral := quoteLiteral(description)
	return fmt.Sprintf(`
do $do$
declare sid uuid;
begin
  select id into sid from vault.secrets where name = %s limit 1;
  if sid is null then
    perform vault.create_secret(%s, %s, %s);
  else
    perform vault.update_secret(sid, %s, %s, %s);
  end if;
end $do$;
`, nameLiteral, value, nameLiteral, descriptionLiteral, value, nameLiteral, descriptionLiteral)
}

func buildWatchCronOnlySQL(projectURL string) string {
	functionURL := quoteLiteral(strings.TrimRight(projectURL, "/") + "/functions/v1/run-watches")
	return fmt.Sprintf(`
create extension if not exists pg_cron;
create extension if not exists pg_net with schema extensions;

do $do$
begin
  if exists (select 1 from cron.job where jobname = 'earthwatch-run') then perform cron.unschedule('earthwatch-run'); end if;
  if exists (select 1 from cron.job where jobname = 'earthwatch-expire') then perform cron.unschedule('earthwatch-expire'); end if;
  if exists (select 1 from cron.job where jobname = 'earthwatch-purge') then perform cron.unschedule('earthwatch-purge'); end if;
end $do$;

select cron.schedule(
  'earthwatch-run',
  '*/5 * * * *',
  $cmd$
  select net.http_post(
    url := %s,
    headers := jsonb_build_object(
      'content-type', 'application/json',
      'x-earthwatch-secret', (select decrypted_secret from vault.decrypted_secrets where name = 'earthwatch_runner_secret')
    ),
    body := '{"mode":"run","batch_size":3}'::jsonb,
    timeout_milliseconds := 120000
  );
  $cmd$
);

select cron.schedule(
  'earthwatch-expire',
  '15 3 * * *',
  $cmd$ select public.earthwatch_expire_watches(); $cmd$
);

select cron.schedule(
  'earthwatch-purge',
  '30 3 * * *',
  $cmd$ select public.earthwatch_purge_expired_watches(); $cmd$
);
`, functionURL)
}

func generateRunnerSecret() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", apperr.Wrap(err, "generate runner secret")
	}
	return hex.EncodeToString(buffer), nil
}

func runSupabase(ctx context.Context, dir string, args ...string) (string, error) {
	command, err := supabaseCommand()
	if err != nil {
		return "", err
	}
	commandArgs := append(append([]string{}, command[1:]...), args...)
	cmd := exec.CommandContext(ctx, command[0], commandArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return stdout.String(), err
		}
		return stdout.String(), fmt.Errorf("%s: %s", err, detail)
	}
	return stdout.String(), nil
}

func supabaseCommand() ([]string, error) {
	if path, err := exec.LookPath("supabase"); err == nil {
		return []string{path}, nil
	}
	if path, err := exec.LookPath("npx"); err == nil {
		return []string{path, "--yes", "supabase"}, nil
	}
	return nil, apperr.New("Supabase CLI not found. Install it from https://supabase.com/docs/guides/cli or make npx available.")
}

func decodeJSON(raw string, target any) error {
	start := strings.IndexAny(raw, "{[")
	if start < 0 {
		return fmt.Errorf("no JSON object or array found in command output")
	}
	decoder := json.NewDecoder(strings.NewReader(raw[start:]))
	return decoder.Decode(target)
}

func writeTempFile(pattern string, data []byte) (string, func(), error) {
	file, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", func() {}, apperr.Wrap(err, "create temporary file")
	}
	path := file.Name()
	cleanup := func() { os.Remove(path) }
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		cleanup()
		return "", func() {}, apperr.Wrap(err, "chmod temporary file")
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		cleanup()
		return "", func() {}, apperr.Wrap(err, "write temporary file")
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", func() {}, apperr.Wrap(err, "close temporary file")
	}
	return path, cleanup, nil
}

func quoteLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func redact(value string, secrets ...string) string {
	for _, secret := range secrets {
		if strings.TrimSpace(secret) != "" {
			value = strings.ReplaceAll(value, secret, "***")
		}
	}
	return value
}

func isSupabaseAuthError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "access token") ||
		strings.Contains(text, "access token not provided") ||
		strings.Contains(text, "not logged in") ||
		strings.Contains(text, "login") ||
		strings.Contains(text, "unauthorized")
}

func vaultSecretExists(ctx context.Context, ref, name string) (bool, error) {
	out, err := runSupabase(ctx, "", "db", "query", "--remote="+ref, "--read-only",
		"select exists(select 1 from vault.secrets where name = "+quoteLiteral(name)+") as exists;")
	if err != nil {
		return false, apperr.Wrap(err, "inspect Vault secret")
	}
	var result dbQueryResult
	if err := decodeJSON(out, &result); err != nil {
		return false, apperr.Wrap(err, "parse Vault secret state")
	}
	if len(result.Rows) == 0 {
		return false, nil
	}
	var row struct {
		Exists bool `json:"exists"`
	}
	if err := json.Unmarshal(result.Rows[0], &row); err != nil {
		return false, apperr.Wrap(err, "parse Vault runner secret row")
	}
	return row.Exists, nil
}
