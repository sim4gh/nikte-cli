package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/olekukonko/tablewriter"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/spf13/cobra"
)

var usersRaw bool

type userAccount struct {
	Email     string `json:"email"`
	Status    string `json:"status"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"createdAt"`
	HasAccess bool   `json:"hasAccess"`
}

func addUsersCommand() {
	usersCmd := &cobra.Command{
		Use:   "users",
		Short: "List the accounts registered in nikte (owner only)",
		Args:  cobra.NoArgs,
		RunE:  runUsers,
	}
	usersCmd.Flags().BoolVar(&usersRaw, "raw", false, "Output as JSON (for piping)")
	rootCmd.AddCommand(usersCmd)
}

func runUsers(cmd *cobra.Command, args []string) error {
	resp, err := api.Get("/users")
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case 200:
	case 403:
		return errors.New("only the owner of nikte can list the accounts")
	default:
		return fmt.Errorf("failed to list users (status %d): %s", resp.StatusCode, resp.GetString("message"))
	}

	var result struct {
		Users []userAccount `json:"users"`
	}
	if err := resp.Unmarshal(&result); err != nil {
		return err
	}
	if usersRaw {
		data, err := json.MarshalIndent(result.Users, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}
	printUsers(os.Stdout, result.Users)
	return nil
}

func printUsers(w io.Writer, users []userAccount) {
	if len(users) == 0 {
		fmt.Fprintln(w, "No users.")
		return
	}
	table := tablewriter.NewWriter(w)
	table.SetHeader([]string{"Email", "Status", "Access", "Created"})
	table.SetAutoWrapText(false)
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	for _, u := range users {
		status := map[string]string{"CONFIRMED": "Confirmed", "UNCONFIRMED": "Not confirmed"}[u.Status]
		if status == "" {
			status = u.Status
		}
		if !u.Enabled {
			status = "Disabled"
		}
		access := "No"
		if u.HasAccess && u.Enabled {
			access = "Yes"
		}
		created := "-"
		if t, err := time.Parse(time.RFC3339, u.CreatedAt); err == nil {
			created = t.Local().Format("Jan 2, 2006")
		}
		email := u.Email
		if email == "" {
			email = "(no email)"
		}
		table.Append([]string{email, status, access, created})
	}
	table.Render()
	fmt.Fprintf(w, "\nTotal: %d users\n", len(users))
}
