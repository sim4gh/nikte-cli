package cli

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/sim4gh/nikte-cli/internal/config"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

var configForce bool

func addConfigCommand() {
	configCmd := &cobra.Command{
		Use:   "config [subcommand] [args...]",
		Short: i18n.T("Manage configuration"),
		Long: i18n.L(`Manage configuration

Subcommands:
  (none)              Show all config values
  get <key>           Get a specific value
  set <key> <value>   Set a value
  path                Show config file location
  reset               Clear all config

Allowed keys to set: baseurl, default_ttl, quiet, lang
Protected keys (read-only): id_token, access_token, refresh_token, logged_in_at

Examples:
  nk config                   Show all config
    ├ get baseurl              Get baseurl value
    ├ set default_ttl 7d       Set default TTL
    ├ set quiet true           Enable quiet mode
    ├ set lang es              Set the language (es or en)
    ├ path                     Show config file path
    ├ reset                    Reset all config
    └ reset --force            Reset without confirmation`, `Ver y cambiar la configuración

Subcomandos:
  (ninguno)            Mostrar toda la configuración
  get <clave>          Ver un valor
  set <clave> <valor>  Cambiar un valor
  path                 Mostrar dónde está el archivo de configuración
  reset                Borrar toda la configuración

Claves que puede cambiar: baseurl, default_ttl, quiet, lang
Claves protegidas (sólo lectura): id_token, access_token, refresh_token, logged_in_at

Ejemplos:
  nk config                   Mostrar toda la configuración
    ├ get baseurl              Ver la dirección del servidor
    ├ set default_ttl 7d       Cambiar la duración predeterminada
    ├ set quiet true           Activar el modo silencioso
    ├ set lang en              Cambiar el idioma (es o en)
    ├ path                     Mostrar dónde está el archivo
    ├ reset                    Borrar toda la configuración
    └ reset --force            Borrarla sin confirmar`),
		RunE: runConfig,
	}

	configCmd.Flags().BoolVarP(&configForce, "force", "f", false, i18n.T("Skip confirmation for reset"))

	rootCmd.AddCommand(configCmd)
}

func runConfig(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return showAllConfig()
	}

	subcommand := args[0]

	switch subcommand {
	case "get":
		if len(args) < 2 {
			return errors.New(i18n.T("please specify a key to get. Usage: nk config get <key>"))
		}
		return getConfigValue(args[1])

	case "set":
		if len(args) < 3 {
			return errors.New(i18n.T("please specify a key and value to set. Usage: nk config set <key> <value>"))
		}
		return setConfigValue(args[1], args[2])

	case "path":
		return showConfigPath()

	case "reset":
		return resetConfig()

	default:
		return fmt.Errorf(i18n.T("unknown subcommand %q. Available subcommands: get, set, path, reset"), subcommand)
	}
}

func showAllConfig() error {
	cfg := config.Get()

	fmt.Println(i18n.T("\nConfiguration:"))
	fmt.Println(strings.Repeat("-", 50))

	if cfg == nil {
		fmt.Println(i18n.T("No configuration values set."))
		fmt.Println()
		return nil
	}

	// Show values in order
	showConfigLine("baseurl", cfg.BaseURL, false)
	showConfigLine("default_ttl", cfg.DefaultTTL, false)
	showConfigLine("quiet", fmt.Sprintf("%v", cfg.Quiet), false)
	showConfigLine("lang", cfg.Lang, false)
	showConfigLine("logged_in_at", cfg.LoggedInAt, true)
	showConfigLine("id_token", cfg.IDToken, true)
	showConfigLine("access_token", cfg.AccessToken, true)
	showConfigLine("refresh_token", cfg.RefreshToken, true)

	fmt.Println()
	return nil
}

func showConfigLine(key, value string, protected bool) {
	displayValue := value
	if value == "" {
		displayValue = i18n.T("(not set)")
	} else if protected && len(value) > 8 {
		displayValue = util.MaskToken(value)
	}

	suffix := ""
	if protected {
		suffix = i18n.T(" (protected)")
	}

	fmt.Printf("  %s: %s%s\n", key, displayValue, suffix)
}

func getConfigValue(key string) error {
	cfg := config.Get()
	if cfg == nil {
		return fmt.Errorf(i18n.T("key %q is not set"), key)
	}

	var value string
	switch key {
	case "baseurl":
		value = cfg.BaseURL
	case "default_ttl":
		value = cfg.DefaultTTL
	case "quiet":
		value = fmt.Sprintf("%v", cfg.Quiet)
	case "lang":
		value = cfg.Lang
	case "logged_in_at":
		value = cfg.LoggedInAt
	case "id_token":
		value = util.MaskToken(cfg.IDToken)
	case "access_token":
		value = util.MaskToken(cfg.AccessToken)
	case "refresh_token":
		value = util.MaskToken(cfg.RefreshToken)
	default:
		return fmt.Errorf(i18n.T("unknown key %q"), key)
	}

	if value == "" {
		fmt.Printf(i18n.T("Key %q is not set.\n"), key)
	} else {
		fmt.Println(value)
	}
	return nil
}

func setConfigValue(key, value string) error {
	// Check if key is protected
	if config.IsProtectedKey(key) {
		return fmt.Errorf(i18n.T("%q is a protected key and cannot be modified manually. Protected keys: %s"),
			key, strings.Join(config.ProtectedKeys, ", "))
	}

	// Check if key is allowed
	if !config.IsAllowedKey(key) {
		return fmt.Errorf(i18n.T("%q is not a valid configuration key. Allowed keys: %s"),
			key, strings.Join(config.AllowedKeys, ", "))
	}

	// Validate specific keys
	switch key {
	case "baseurl":
		if _, err := url.Parse(value); err != nil {
			return fmt.Errorf(i18n.T("%q is not a valid URL"), value)
		}
	case "quiet":
		if value != "true" && value != "false" {
			return errors.New(i18n.T("\"quiet\" must be \"true\" or \"false\""))
		}
	case "lang":
		if !i18n.IsSupported(value) {
			return errors.New(i18n.T("\"lang\" must be \"es\" or \"en\""))
		}
	case "default_ttl":
		if !util.IsValidTTL(value) {
			return errors.New(i18n.T("\"default_ttl\" must be in format like \"30s\", \"60m\", \"24h\", or \"7d\""))
		}
	}

	if err := config.Set(key, value); err != nil {
		return err
	}

	fmt.Printf(i18n.T("Set %q to %q\n"), key, value)
	return nil
}

func showConfigPath() error {
	fmt.Println(config.Path())
	return nil
}

func resetConfig() error {
	if !configForce {
		fmt.Print(i18n.T("Are you sure you want to reset all configuration? This will log you out. [y/N]: "))

		reader := bufio.NewReader(os.Stdin)
		response, err := reader.ReadString('\n')
		if err != nil {
			return err
		}

		if !isYes(response) {
			fmt.Println(i18n.T("Reset cancelled."))
			return nil
		}
	}

	if err := config.Clear(); err != nil {
		return err
	}

	fmt.Println(i18n.T("Configuration reset. All values have been cleared."))
	return nil
}
