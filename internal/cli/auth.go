package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/briandowns/spinner"
	"github.com/pkg/browser"
	"github.com/sim4gh/nikte-cli/internal/auth"
	"github.com/sim4gh/nikte-cli/internal/config"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/spf13/cobra"
)

func addAuthCommands() {
	authCmd := &cobra.Command{
		Use:   "auth",
		Short: i18n.T("Authentication commands"),
	}

	authCmd.AddCommand(loginCmd)
	authCmd.AddCommand(logoutCmd)
	authCmd.AddCommand(whoamiCmd)
	authCmd.AddCommand(statusCmd)

	rootCmd.AddCommand(authCmd)
}

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: i18n.T("Login using device flow authentication"),
	RunE:  runLogin,
}

var logoutCmd = &cobra.Command{
	Use:   "logout",
	Short: i18n.T("Clear stored credentials and logout"),
	RunE:  runLogout,
}

var whoamiCmd = &cobra.Command{
	Use:   "whoami",
	Short: i18n.T("Show current user information"),
	RunE:  runWhoami,
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: i18n.T("Check authentication health (live connectivity + token validity)"),
	RunE:  runStatus,
}

func runLogin(cmd *cobra.Command, args []string) error {
	// Initialize device authorization
	deviceAuth, err := auth.InitiateDeviceAuth()
	if err != nil {
		return fmt.Errorf(i18n.T("failed to initiate device authorization: %w"), err)
	}

	// Display verification URL and user code
	fmt.Println(i18n.T("\nTo complete authentication, please visit:"))
	fmt.Printf("  %s\n", deviceAuth.VerificationURIComplete)
	fmt.Printf(i18n.T("\nUser Code: %s\n\n"), deviceAuth.UserCode)

	// Try to open browser
	_ = browser.OpenURL(deviceAuth.VerificationURIComplete)

	// Start spinner
	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = i18n.T(" Waiting for you to complete the login in the browser...")
	s.Start()

	// Poll for token
	tokenResp, err := auth.PollForToken(deviceAuth.DeviceCode, deviceAuth.Interval, deviceAuth.ExpiresIn)
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Println(i18n.T("Login successful!"))

	// Load or create config
	cfg, err := config.Load()
	if err != nil {
		cfg = &config.Config{}
	}

	// Store credentials
	cfg.BaseURL = auth.BaseURL
	cfg.IDToken = tokenResp.IDToken
	cfg.AccessToken = tokenResp.AccessToken
	cfg.RefreshToken = tokenResp.RefreshToken
	cfg.LoggedInAt = time.Now().Format(time.RFC3339)

	if err := config.SetConfig(cfg); err != nil {
		return fmt.Errorf(i18n.T("failed to save credentials: %w"), err)
	}

	fmt.Println(i18n.T("\nAuthentication complete! You are now logged in."))
	return nil
}

func runLogout(cmd *cobra.Command, args []string) error {
	cfg := config.Get()
	if cfg == nil || cfg.BaseURL == "" {
		fmt.Println(i18n.T("You are not currently logged in."))
		return nil
	}

	// Clear all stored credentials
	lang := cfg.Lang
	if err := config.Clear(); err != nil {
		return fmt.Errorf(i18n.T("failed to clear credentials: %w"), err)
	}

	// The language is a preference, not a credential.
	if lang != "" {
		if err := config.Set("lang", lang); err != nil {
			return err
		}
	}

	fmt.Println(i18n.T("Successfully logged out. All credentials have been cleared."))
	return nil
}

func runStatus(cmd *cobra.Command, args []string) error {
	cfg := config.Get()
	if cfg == nil || cfg.BaseURL == "" || cfg.AccessToken == "" {
		fmt.Println(i18n.T("Not logged in."))
		fmt.Println(i18n.T("Run \"nk auth login\" to authenticate."))
		return nil
	}

	fmt.Println(i18n.T("\nAuthentication Status:"))
	fmt.Println("----------------------")
	fmt.Printf(i18n.T("API endpoint:  %s\n"), cfg.BaseURL)
	fmt.Printf(i18n.T("Auth endpoint: %s\n"), auth.CognitoDomain)

	if payload, err := auth.DecodeJWT(cfg.IDToken); err == nil && payload.Email != "" {
		fmt.Printf(i18n.T("Logged in as:  %s\n"), payload.Email)
	}

	// Local check: short-lived ID token expiry (the one that triggers refresh).
	fmt.Println()
	if expiry, err := auth.GetTokenExpiry(cfg.IDToken); err == nil {
		if auth.IsTokenExpired(cfg.IDToken) {
			fmt.Println(i18n.T("Access token:  expired — auto-refreshes on next command (see Token usable below)"))
		} else {
			fmt.Printf(i18n.T("Access token:  valid (expires in %s)\n"), time.Until(expiry).Round(time.Minute))
		}
	}

	// Live check 1: can we actually reach the auth host? (Catches a dead/migrated
	// pool or DNS failure — the thing a local-only `whoami` cannot see.)
	allOK := true
	if err := auth.CheckAuthEndpoint(); err != nil {
		allOK = false
		fmt.Printf(i18n.T("Auth reachable: NO — %s\n"), err)
		if strings.Contains(err.Error(), "no such host") {
			fmt.Println(i18n.T("                → the auth host does not resolve. Your nk may be"))
			fmt.Println(i18n.T("                  outdated (pointing at a retired pool). Try:"))
			fmt.Println(i18n.T("                  brew upgrade nikte && nk auth login"))
		}
	} else {
		fmt.Println(i18n.T("Auth reachable: yes"))
	}

	// Live check 2: can we obtain a usable token? (Refreshes against Cognito if the
	// access token is expired — exercises the exact path that fails after idle.)
	if _, err := auth.EnsureValidToken(); err != nil {
		allOK = false
		fmt.Printf(i18n.T("Token usable:  NO — %s\n"), err)
		if errors.Is(err, auth.ErrNoRefreshToken) || strings.Contains(err.Error(), "invalid_grant") {
			fmt.Println(i18n.T("                → run \"nk auth login\" to re-authenticate."))
		}
	} else {
		fmt.Println(i18n.T("Token usable:  yes"))
	}

	fmt.Println()
	if allOK {
		fmt.Println(i18n.T("Status: OK — you are ready to use nk."))
	} else {
		fmt.Println(i18n.T("Status: PROBLEM — see above."))
	}
	fmt.Println()
	return nil
}

func runWhoami(cmd *cobra.Command, args []string) error {
	cfg := config.Get()
	if cfg == nil || cfg.BaseURL == "" || cfg.AccessToken == "" {
		fmt.Println(i18n.T("You are not currently logged in."))
		fmt.Println(i18n.T("Run \"nk auth login\" to authenticate."))
		return nil
	}

	fmt.Println(i18n.T("\nCurrent Authentication Status:"))
	fmt.Println("------------------------------")
	fmt.Printf(i18n.T("Base URL: %s\n"), cfg.BaseURL)

	// Decode and display ID token payload if available
	if cfg.IDToken != "" {
		payload, err := auth.DecodeJWT(cfg.IDToken)
		if err == nil {
			fmt.Println(i18n.T("\nUser Information:"))
			if payload.Sub != "" {
				fmt.Printf(i18n.T("  User ID: %s\n"), payload.Sub)
			}
			if payload.Email != "" {
				fmt.Printf(i18n.T("  Email: %s\n"), payload.Email)
			}
			if payload.Name != "" {
				fmt.Printf(i18n.T("  Name: %s\n"), payload.Name)
			}
			if payload.PreferredUsername != "" {
				fmt.Printf(i18n.T("  Username: %s\n"), payload.PreferredUsername)
			}
		}
	}

	// Show session expiration
	if cfg.LoggedInAt != "" {
		loginDate, err := time.Parse(time.RFC3339, cfg.LoggedInAt)
		if err == nil {
			sessionExpiry := loginDate.AddDate(1, 0, 0) // 365 days
			daysRemaining := int(time.Until(sessionExpiry).Hours() / 24)

			fmt.Println(i18n.T("\nSession Information:"))
			fmt.Printf(i18n.T("  Logged in: %s\n"), i18n.DateTime(loginDate.Local()))
			fmt.Printf(i18n.T("  Session expires: %s\n"), i18n.DateTime(sessionExpiry.Local()))
			if daysRemaining > 0 {
				fmt.Printf(i18n.T("  Status: Valid (%d days remaining)\n"), daysRemaining)
			} else {
				fmt.Println(i18n.T("  Status: EXPIRED (please login again)"))
			}
		}
	} else {
		fmt.Println(i18n.T("\nSession Information:"))
		fmt.Println(i18n.T("  Session expires: ~1 year from login"))
		fmt.Println(i18n.T("  (Re-login to see exact expiration date)"))
	}

	fmt.Println()
	return nil
}
