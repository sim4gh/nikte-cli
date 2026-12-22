package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/briandowns/spinner"
	"github.com/olekukonko/tablewriter"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

var (
	sharePublic   bool
	sharePassword string
	shareExpires  string
	shareTitle    string
	shareDesc     string
	shareQR       bool
	shareMaxViews int
)

const defaultShareExpiryDays = 1

// shareListLimit is the most shares the backend returns in one response.
const shareListLimit = 100

func addShareCommand() {
	shareCmd := &cobra.Command{
		Use:   "sh <id>",
		Short: "Share item (Pro only)",
		Long: `Share item (Pro only)

Examples:
  nk sh <id>                  Create public share link
    ├ --password x             Password-protected share
    ├ --expires 7d             Share expires in 7 days
    └ --title "My Doc"         Share with title and description

All shares use share.nikte.co/{id}`,
		Aliases: []string{"share"},
		Args:    cobra.ExactArgs(1),
		RunE:    runShare,
	}

	shareCmd.Flags().BoolVarP(&sharePublic, "public", "p", false, "Public share (default)")
	shareCmd.Flags().StringVar(&sharePassword, "password", "", "Password-protected share")
	shareCmd.Flags().StringVar(&shareExpires, "expires", "", "Share expiration (default: 24h, e.g., 7d)")
	shareCmd.Flags().StringVar(&shareTitle, "title", "", "Share title for social previews")
	shareCmd.Flags().StringVar(&shareDesc, "desc", "", "Share description for social previews")
	shareCmd.Flags().BoolVar(&shareQR, "qr", false, "Print a scannable QR code of the share URL")
	shareCmd.Flags().IntVar(&shareMaxViews, "max-views", 0, "Burn-after-read: delete the link after N views")

	// nk sh ls — list your shares with view counts (analytics)
	shareListCmd := &cobra.Command{
		Use:     "ls",
		Short:   "List your shares with view counts",
		Aliases: []string{"list"},
		Args:    cobra.NoArgs,
		RunE:    runShareList,
	}
	shareCmd.AddCommand(shareListCmd)

	rootCmd.AddCommand(shareCmd)
}

func runShare(cmd *cobra.Command, args []string) error {
	id := args[0]

	if err := validateShareExpires(shareExpires); err != nil {
		return err
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = " Creating share link..."
	s.Start()

	// Try to share as a file first
	result := shareFile(id)

	// If file not found, try sharing as a short
	if !result.success && result.reason == "not_found" {
		result = shareShort(id)
	}

	s.Stop()

	if result.success {
		displayShareSuccess(result.data)

		// Copy share URL to clipboard
		if result.data.ShareURL != "" {
			if err := clipboard.WriteAll(result.data.ShareURL); err == nil {
				fmt.Println("\n(Share URL copied to clipboard)")
			}
		}
		if shareQR {
			printQR(result.data.ShareURL)
		}
		return nil
	}

	// Handle errors
	switch result.reason {
	case "pro_required":
		return fmt.Errorf(`sharing requires a Pro subscription

To share content:
  1. Upgrade to Pro for sharing capabilities
  2. Use "nk files add <path>" to upload files
  3. Use "nk sh <id>" to create share links`)
	case "not_found":
		return fmt.Errorf("no shareable item found with ID %q. Sharing is available for Pro files and shorts", id)
	default:
		if result.message != "" {
			return fmt.Errorf("%s", result.message)
		}
		return fmt.Errorf("failed to create share (unknown error)")
	}
}

type shareResult struct {
	success bool
	reason  string
	message string
	data    shareData
}

type shareData struct {
	ShareID     string `json:"shareId"`
	ShareURL    string `json:"shareUrl"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	IsPublic    bool   `json:"isPublic"`
	ExpiresAt   int64  `json:"expiresAt"`
	Password    string `json:"password"`
	MaxViews    *int   `json:"maxViews"`
}

func shareFile(id string) shareResult {
	body := buildShareBody()

	resp, err := api.Post(fmt.Sprintf("/files/%s/share", id), body)
	if err != nil {
		return shareResult{success: false, reason: "error", message: err.Error()}
	}

	if resp.StatusCode == 403 {
		return shareResult{success: false, reason: "pro_required"}
	}

	if resp.StatusCode == 404 {
		return shareResult{success: false, reason: "not_found"}
	}

	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		msg := resp.GetString("message")
		if msg == "" {
			msg = resp.GetString("error")
		}
		// For server errors (5xx), include status code for clarity
		if resp.StatusCode >= 500 {
			if msg == "" {
				msg = fmt.Sprintf("server error (status %d)", resp.StatusCode)
			} else {
				msg = fmt.Sprintf("%s (server error %d)", msg, resp.StatusCode)
			}
		} else if msg == "" {
			msg = fmt.Sprintf("status %d: %s", resp.StatusCode, string(resp.Body))
		}
		return shareResult{success: false, reason: "error", message: msg}
	}

	var data shareData
	resp.Unmarshal(&data)

	// Handle URL field variations
	if data.ShareURL == "" && data.URL != "" {
		data.ShareURL = data.URL
	}

	return shareResult{success: true, data: data}
}

func shareShort(id string) shareResult {
	body := buildShareBody()

	resp, err := api.Post(fmt.Sprintf("/shorts/%s/share", id), body)
	if err != nil {
		return shareResult{success: false, reason: "error", message: err.Error()}
	}

	if resp.StatusCode == 403 {
		return shareResult{success: false, reason: "pro_required"}
	}

	if resp.StatusCode == 404 {
		return shareResult{success: false, reason: "not_found"}
	}

	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		msg := resp.GetString("message")
		if msg == "" {
			msg = resp.GetString("error")
		}
		// For server errors (5xx), include status code for clarity
		if resp.StatusCode >= 500 {
			if msg == "" {
				msg = fmt.Sprintf("server error (status %d)", resp.StatusCode)
			} else {
				msg = fmt.Sprintf("%s (server error %d)", msg, resp.StatusCode)
			}
		} else if msg == "" {
			msg = fmt.Sprintf("status %d: %s", resp.StatusCode, string(resp.Body))
		}
		return shareResult{success: false, reason: "error", message: msg}
	}

	var data shareData
	resp.Unmarshal(&data)

	// Handle URL field variations
	if data.ShareURL == "" && data.URL != "" {
		data.ShareURL = data.URL
	}

	return shareResult{success: true, data: data}
}

func buildShareBody() map[string]interface{} {
	isPublic := sharePublic || sharePassword == ""
	expiresInDays := parseExpiresToDays(shareExpires)

	body := map[string]interface{}{
		"isPublic": isPublic,
	}

	if sharePassword != "" {
		body["password"] = sharePassword
		body["isPublic"] = false
	}

	if expiresInDays > 0 {
		body["expiresInDays"] = expiresInDays
	}

	if shareTitle != "" {
		body["title"] = shareTitle
	}

	if shareDesc != "" {
		body["description"] = shareDesc
	}

	if shareMaxViews > 0 {
		body["maxViews"] = shareMaxViews
	}

	return body
}

func validateShareExpires(expires string) error {
	if expires == "" {
		return nil
	}
	if days, err := strconv.Atoi(strings.TrimSuffix(expires, "d")); err == nil && strings.HasSuffix(expires, "d") && days > 0 {
		return nil
	}
	if _, err := util.ParseTTL(expires); err != nil {
		return fmt.Errorf("invalid --expires value %q. Use a format like 12h or 7d", expires)
	}
	return nil
}

func parseExpiresToDays(expiresStr string) int {
	if expiresStr == "" {
		return defaultShareExpiryDays
	}

	// Handle day format directly
	if strings.HasSuffix(expiresStr, "d") {
		dayStr := strings.TrimSuffix(expiresStr, "d")
		if days, err := strconv.Atoi(dayStr); err == nil {
			return days
		}
	}

	// Convert TTL to days
	seconds, err := util.ParseTTL(expiresStr)
	if err != nil {
		return defaultShareExpiryDays
	}

	days := (seconds + 86400 - 1) / 86400 // Round up to nearest day
	if days < 1 {
		return 1
	}
	return days
}

func runShareList(cmd *cobra.Command, args []string) error {
	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = " Loading shares..."
	s.Start()

	resp, err := api.Get(fmt.Sprintf("/shares?limit=%d", shareListLimit))
	s.Stop()
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("failed to list shares: %s", resp.GetString("message"))
	}

	var result struct {
		Shares []struct {
			ShareID   string `json:"shareId"`
			ShareURL  string `json:"shareUrl"`
			Type      string `json:"type"`
			Filename  string `json:"filename"`
			Title     string `json:"title"`
			ViewCount int    `json:"viewCount"`
			MaxViews  *int   `json:"maxViews"`
			ExpiresAt int64  `json:"expiresAt"`
		} `json:"shares"`
	}
	if err := resp.Unmarshal(&result); err != nil {
		return err
	}

	if len(result.Shares) == 0 {
		fmt.Println("No shares.")
		return nil
	}

	table := tablewriter.NewWriter(os.Stdout)
	table.SetHeader([]string{"Share ID", "Type", "Views", "Label", "Expires", "URL"})
	table.SetBorder(true)
	table.SetAutoWrapText(false)
	table.SetAlignment(tablewriter.ALIGN_LEFT)

	for _, sh := range result.Shares {
		views := strconv.Itoa(sh.ViewCount)
		if sh.MaxViews != nil {
			views = fmt.Sprintf("%d/%d", sh.ViewCount, *sh.MaxViews)
		}
		label := sh.Title
		if label == "" {
			label = sh.Filename
		}
		expiry := "never"
		if sh.ExpiresAt > 0 {
			expiry = util.FormatExpiry(sh.ExpiresAt)
		}
		table.Append([]string{sh.ShareID, sh.Type, views, util.Truncate(label, 24), expiry, sh.ShareURL})
	}
	table.Render()

	if len(result.Shares) >= shareListLimit {
		fmt.Printf("\nShowing %d shares. There may be more: the server returns at most %d.\n", len(result.Shares), shareListLimit)
		return nil
	}
	fmt.Printf("\nTotal: %d shares\n", len(result.Shares))
	return nil
}

func displayShareSuccess(share shareData) {
	fmt.Println("Share created!")
	fmt.Println()

	fmt.Printf("Share ID: %s\n", share.ShareID)
	if share.Title != "" {
		fmt.Printf("Title: %s\n", share.Title)
	}
	if share.Description != "" {
		fmt.Printf("Description: %s\n", share.Description)
	}

	shareType := "Public"
	if !share.IsPublic {
		shareType = "Password Protected"
	}
	fmt.Printf("Type: %s\n", shareType)

	if share.ExpiresAt > 0 {
		fmt.Printf("Expires: %s\n", time.Unix(share.ExpiresAt, 0).Format("Jan 2, 2006 3:04 PM"))
	}

	if share.MaxViews != nil && *share.MaxViews > 0 {
		noun := "views"
		if *share.MaxViews == 1 {
			noun = "view"
		}
		fmt.Printf("Burn after: %d %s\n", *share.MaxViews, noun)
	}

	fmt.Println()
	fmt.Println("Share URL:")
	fmt.Println(share.ShareURL)
}
