package cli

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/briandowns/spinner"
	"github.com/olekukonko/tablewriter"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/spf13/cobra"
)

// shareOwnerPage is where the link's owner sees its history and edits it.
const shareOwnerPage = "https://nikte.co/s/"

// recentVisits is the most visits the server returns.
const recentVisits = 100

type shareVisit struct {
	OpenedAt       string   `json:"openedAt"`
	UnlockedAt     string   `json:"unlockedAt"`
	WrongPasswords int      `json:"wrongPasswords"`
	PlayedAt       string   `json:"playedAt"`
	Pct            *float64 `json:"pct"`
	DownloadedAt   string   `json:"downloadedAt"`
	Device         string   `json:"device"`
	LastAt         string   `json:"lastAt"`
}

type shareActivity struct {
	Summary struct {
		Opens               int `json:"opens"`
		WrongPasswords      int `json:"wrongPasswords"`
		Plays               int `json:"plays"`
		Finished            int `json:"finished"`
		Downloads           int `json:"downloads"`
		ViewedNotDownloaded int `json:"viewedNotDownloaded"`
	} `json:"summary"`
	Visits    []shareVisit `json:"visits"`
	Truncated bool         `json:"truncated"`
}

func newShareLogCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "log <id>",
		Short:   i18n.T("See what people did with a share"),
		Aliases: []string{"activity"},
		Args:    cobra.ExactArgs(1),
		RunE:    runShareLog,
	}
}

func runShareLog(cmd *cobra.Command, args []string) error {
	id := shareCode(args[0])
	if id == "" {
		return errors.New(i18n.T("write the ID of the share, for example: nk sh log ab"))
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = i18n.T(" Loading activity...")
	s.Start()
	resp, err := api.Get("/shares/" + url.PathEscape(id) + "/activity")
	s.Stop()
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case 200:
	case 403, 404:
		return fmt.Errorf(i18n.T("you have no share with ID %q. See yours with nk sh ls"), id)
	default:
		return fmt.Errorf(i18n.T("failed to load activity: %s"), resp.GetString("message"))
	}

	var activity shareActivity
	if err := resp.Unmarshal(&activity); err != nil {
		return err
	}
	printShareActivity(os.Stdout, activity)
	fmt.Printf(i18n.T("\nHistory and changes: %s\n"), shareOwnerPage+url.PathEscape(id))
	return nil
}

// shareCode accepts a bare code or the whole link, as people paste it.
func shareCode(arg string) string {
	arg = strings.TrimSpace(arg)
	if i := strings.IndexAny(arg, "?#"); i >= 0 {
		arg = arg[:i]
	}
	arg = strings.TrimRight(arg, "/")
	return arg[strings.LastIndex(arg, "/")+1:]
}

func printShareActivity(w io.Writer, a shareActivity) {
	if a.Summary.Opens == 0 && a.Summary.WrongPasswords == 0 && len(a.Visits) == 0 {
		fmt.Fprintln(w, i18n.T("Nobody has opened it yet."))
		return
	}

	fmt.Fprintf(w, i18n.T("Opened: %d\n"), a.Summary.Opens)
	fmt.Fprintf(w, i18n.T("Viewed: %d\n"), a.Summary.Plays)
	fmt.Fprintf(w, i18n.T("Watched to the end (90%% or more): %d\n"), a.Summary.Finished)
	fmt.Fprintf(w, i18n.T("Downloaded: %d\n"), a.Summary.Downloads)
	fmt.Fprintf(w, i18n.T("Viewed, not downloaded: %d\n"), a.Summary.ViewedNotDownloaded)
	fmt.Fprintf(w, i18n.T("Wrong passwords: %d\n"), a.Summary.WrongPasswords)

	if len(a.Visits) > 0 {
		fmt.Fprintln(w)
		table := tablewriter.NewWriter(w)
		table.SetHeader([]string{i18n.T("When"), i18n.T("Device"), i18n.T("Viewed"), i18n.T("Downloaded"), i18n.T("Wrong passwords")})
		table.SetAutoWrapText(false)
		table.SetAlignment(tablewriter.ALIGN_LEFT)
		for _, v := range a.Visits {
			table.Append(visitRow(v))
		}
		table.Render()
		if len(a.Visits) >= recentVisits {
			fmt.Fprintf(w, i18n.T("Only the latest %d visits are listed; the totals count them all.\n"), recentVisits)
		}
	}
	if a.Truncated {
		fmt.Fprintln(w, i18n.T("This share reached its limit of recorded visits. Newer ones are not listed."))
	}
}

func visitRow(v shareVisit) []string {
	when := v.OpenedAt
	if when == "" {
		when = v.LastAt // only tried passwords
	}
	date := "-"
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		date = i18n.DateTime(t.Local())
	}
	viewed := i18n.T("No")
	if v.PlayedAt != "" {
		viewed = i18n.T("Yes")
		if v.Pct != nil {
			viewed = fmt.Sprintf("%d%%", int(*v.Pct)) // never rounds up to "finished"
		}
	}
	downloaded := i18n.T("No")
	if v.DownloadedAt != "" {
		downloaded = i18n.T("Yes")
	}
	device := map[string]string{"mobile": i18n.T("Phone"), "desktop": i18n.T("Computer")}[v.Device]
	if device == "" {
		device = "-"
	}
	return []string{date, device, viewed, downloaded, fmt.Sprint(v.WrongPasswords)}
}
