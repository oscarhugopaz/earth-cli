package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/oscarhugopaz/earth-cli/internal/apperr"
	"github.com/oscarhugopaz/earth-cli/internal/supabase"
	"github.com/oscarhugopaz/earth-cli/watch"
)

func newWatchLoginCommand(env Environment) *cobra.Command {
	var (
		email string
		link  string
	)

	cmd := &cobra.Command{
		Use:   "login --email <email>",
		Short: "Authenticate with your Supabase project",
		Long: `Authenticate with your own Supabase project using a magic link or OTP.

The command sends a magic link to the email, then asks you to paste the magic
link, the final redirect URL, or the 6-digit code. The session is stored in
~/.config/earth/watch-auth.json with 0600 permissions.

Use --link to verify a link or code directly without sending another email.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			configPath := watch.ConfigPath(env.LookupEnv)
			authPath := watch.AuthPath(env.LookupEnv)
			if authPath == "" {
				return apperr.New("cannot determine the watch auth path (HOME or XDG_CONFIG_HOME is required)")
			}
			cfg, found, err := watch.LoadConfig(configPath)
			if err != nil {
				return apperr.Wrap(err, "read watch config")
			}
			if !found || strings.TrimSpace(cfg.Supabase.URL) == "" || strings.TrimSpace(cfg.Supabase.AnonKey) == "" {
				return apperr.Usage("watch login requires an initialized project; run `earth watch init` first")
			}

			input := strings.TrimSpace(link)
			if input == "" {
				if strings.TrimSpace(email) == "" {
					return apperr.Usage("watch login requires --email <email> or --link <url-or-code>")
				}
				client := supabase.New(cfg.Supabase.URL, cfg.Supabase.AnonKey)
				if err := client.SendOTP(cmd.Context(), strings.TrimSpace(email)); err != nil {
					return apperr.Wrap(err, "send Supabase magic link")
				}
				fmt.Fprintln(env.Stdout, "Check your email.")
				fmt.Fprintln(env.Stdout, "Paste the magic link, the final redirect URL, or the 6-digit code:")
				scanner := bufio.NewScanner(env.Stdin)
				if !scanner.Scan() {
					if err := scanner.Err(); err != nil {
						return apperr.Wrap(err, "read verification input")
					}
					return apperr.New("no verification input received")
				}
				input = strings.TrimSpace(scanner.Text())
			}

			client := supabase.New(cfg.Supabase.URL, cfg.Supabase.AnonKey)
			session, err := client.Verify(cmd.Context(), strings.TrimSpace(email), input)
			if err != nil {
				return apperr.Wrap(err, "verify Supabase login")
			}
			if session.UserID == "" {
				client.SetAccessToken(session.AccessToken)
				if userID, userEmail, userErr := client.User(cmd.Context()); userErr == nil {
					session.UserID = userID
					session.Email = titleOr(session.Email, userEmail)
				}
			}
			if err := watch.SaveSession(authPath, watch.Session{
				AccessToken:  session.AccessToken,
				RefreshToken: session.RefreshToken,
				ExpiresAt:    session.ExpiresAt,
				UserID:       session.UserID,
				Email:        titleOr(session.Email, email),
			}); err != nil {
				return apperr.Wrap(err, "save watch session")
			}

			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
				return json.NewEncoder(env.Stdout).Encode(map[string]any{
					"email":      titleOr(session.Email, email),
					"user_id":    session.UserID,
					"expires_at": session.ExpiresAt,
					"session":    authPath,
				})
			}
			fmt.Fprintln(env.Stdout, "✓ logged in")
			if value := titleOr(session.Email, email); value != "" {
				fmt.Fprintf(env.Stdout, "  email     %s\n", value)
			}
			if session.UserID != "" {
				fmt.Fprintf(env.Stdout, "  user      %s\n", session.UserID)
			}
			fmt.Fprintf(env.Stdout, "  session   %s\n", authPath)
			return nil
		},
	}

	cmd.Flags().StringVar(&email, "email", "", "email address for the magic link")
	cmd.Flags().StringVar(&link, "link", "", "verify a magic link, redirect URL, or 6-digit code directly")
	return cmd
}

func newWatchLogoutCommand(env Environment) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the local Supabase session",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			authPath := watch.AuthPath(env.LookupEnv)
			if err := watch.ClearSession(authPath); err != nil {
				return apperr.Wrap(err, "clear watch session")
			}
			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
				return json.NewEncoder(env.Stdout).Encode(map[string]any{"logged_out": true})
			}
			fmt.Fprintln(env.Stdout, "✓ logged out")
			return nil
		},
	}
}
