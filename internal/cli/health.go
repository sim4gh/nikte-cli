package cli

import (
	"fmt"

	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/spf13/cobra"
)

func addHealthCommand() {
	rootCmd.AddCommand(healthCmd)
}

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: i18n.T("Check system health status"),
	RunE:  runHealth,
}

func runHealth(cmd *cobra.Command, args []string) error {
	resp, err := api.GetNoAuth("/health")
	if err != nil {
		return err
	}

	if resp.StatusCode != 200 {
		return fmt.Errorf(i18n.T("health check failed with status %d"), resp.StatusCode)
	}

	var health struct {
		Status    string `json:"status"`
		Message   string `json:"message"`
		Timestamp string `json:"timestamp"`
	}

	if err := resp.Unmarshal(&health); err != nil {
		return fmt.Errorf(i18n.T("failed to parse health response: %w"), err)
	}

	fmt.Printf(i18n.T("Status: %s\n"), healthText(health.Status))
	fmt.Printf(i18n.T("Message: %s\n"), healthText(health.Message))
	fmt.Printf(i18n.T("Timestamp: %s\n"), health.Timestamp)

	return nil
}

// healthText translates the two values the backend sends when all is well.
func healthText(s string) string {
	switch s {
	case "healthy":
		return i18n.T("healthy")
	case "All systems operational":
		return i18n.T("All systems operational")
	}
	return s
}
