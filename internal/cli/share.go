package cli

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/briandowns/spinner"
	"github.com/olekukonko/tablewriter"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/i18n"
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
const shareListLimit = 1000

func addShareCommand() {
	shareCmd := &cobra.Command{
		Use:   "sh <id>",
		Short: i18n.T("Share item (Pro only)"),
		Long: i18n.L(`Share item (Pro only)

Examples:
  nk sh <id>                  Create public share link
    ├ --password x             Password-protected share
    ├ --expires 7d             Share expires in 7 days
    └ --title "My Doc"         Share with title and description
  nk sh log <id>              See if it was opened, viewed or downloaded

All shares use nikte.co/{id}`, `Compartir un elemento con un enlace (sólo Pro)

Ejemplos:
  nk sh <id>                  Crear un enlace público
    ├ --password x             Enlace con contraseña
    ├ --expires 7d             El enlace vence en 7 días
    └ --title "Mi documento"   Enlace con título y descripción
  nk sh log <id>              Ver si lo abrieron, lo vieron o lo bajaron

Todos los enlaces usan nikte.co/{id}`),
		Aliases: []string{"share"},
		Args:    cobra.ExactArgs(1),
		RunE:    runShare,
	}

	shareCmd.Flags().BoolVarP(&sharePublic, "public", "p", false, i18n.T("Public share (default)"))
	shareCmd.Flags().StringVar(&sharePassword, "password", "", i18n.T("Password-protected share"))
	shareCmd.Flags().StringVar(&shareExpires, "expires", "", i18n.T("Share expiration (default: 24h, e.g., 7d)"))
	shareCmd.Flags().StringVar(&shareTitle, "title", "", i18n.T("Share title for social previews"))
	shareCmd.Flags().StringVar(&shareDesc, "desc", "", i18n.T("Share description for social previews"))
	shareCmd.Flags().BoolVar(&shareQR, "qr", false, i18n.T("Print a scannable QR code of the share URL"))
	shareCmd.Flags().IntVar(&shareMaxViews, "max-views", 0, i18n.T("Burn-after-read: delete the link after N views"))

	// nk sh ls — list your shares with view counts (analytics)
	shareListCmd := &cobra.Command{
		Use:     "ls",
		Short:   i18n.T("List your shares with view counts"),
		Aliases: []string{"list"},
		Args:    cobra.NoArgs,
		RunE:    runShareList,
	}
	shareCmd.AddCommand(shareListCmd)

	// nk sh log <id> — whether it was opened, viewed or downloaded
	shareCmd.AddCommand(newShareLogCommand())

	rootCmd.AddCommand(shareCmd)
}

func runShare(cmd *cobra.Command, args []string) error {
	id := args[0]

	if err := validateShareExpires(shareExpires); err != nil {
		return err
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = i18n.T(" Creating share link...")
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
				fmt.Println(i18n.T("\n(Share URL copied to clipboard)"))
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
		return errors.New(i18n.T(`sharing requires a Pro subscription

To share content:
  1. Upgrade to Pro for sharing capabilities
  2. Use "nk files add <path>" to upload files
  3. Use "nk sh <id>" to create share links`))
	case "not_found":
		return fmt.Errorf(i18n.T("no shareable item found with ID %q. Sharing is available for Pro files and shorts"), id)
	default:
		if result.message != "" {
			return fmt.Errorf("%s", result.message)
		}
		return errors.New(i18n.T("failed to create share (unknown error)"))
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
				msg = fmt.Sprintf(i18n.T("server error (status %d)"), resp.StatusCode)
			} else {
				msg = fmt.Sprintf(i18n.T("%s (server error %d)"), msg, resp.StatusCode)
			}
		} else if msg == "" {
			msg = fmt.Sprintf(i18n.T("status %d: %s"), resp.StatusCode, string(resp.Body))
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
				msg = fmt.Sprintf(i18n.T("server error (status %d)"), resp.StatusCode)
			} else {
				msg = fmt.Sprintf(i18n.T("%s (server error %d)"), msg, resp.StatusCode)
			}
		} else if msg == "" {
			msg = fmt.Sprintf(i18n.T("status %d: %s"), resp.StatusCode, string(resp.Body))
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
		return fmt.Errorf(i18n.T("invalid --expires value %q. Use a format like 12h or 7d"), expires)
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
	s.Suffix = i18n.T(" Loading shares...")
	s.Start()

	resp, err := api.Get(fmt.Sprintf("/shares?limit=%d", shareListLimit))
	s.Stop()
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf(i18n.T("failed to list shares: %s"), resp.GetString("message"))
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
		Total int `json:"total"`
	}
	if err := resp.Unmarshal(&result); err != nil {
		return err
	}

	if len(result.Shares) == 0 {
		fmt.Println(i18n.T("No shares."))
		return nil
	}

	table := tablewriter.NewWriter(os.Stdout)
	table.SetHeader([]string{i18n.T("Share ID"), i18n.T("Type"), i18n.T("Views"), i18n.T("Label"), i18n.T("Expires"), "URL"})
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
		expiry := i18n.T("never")
		if sh.ExpiresAt > 0 {
			expiry = util.FormatExpiry(sh.ExpiresAt)
		}
		table.Append([]string{sh.ShareID, sharedType(sh.Type), views, util.Truncate(label, 24), expiry, sh.ShareURL})
	}
	table.Render()

	if result.Total > len(result.Shares) {
		fmt.Printf(i18n.T("\nShowing the newest %d of %d shares\n"), len(result.Shares), result.Total)
		return nil
	}
	fmt.Printf(i18n.T("\nTotal: %d shares\n"), len(result.Shares))
	return nil
}

// sharedType names what was shared; the server sends it in English.
func sharedType(t string) string {
	switch t {
	case "text":
		return i18n.T("text")
	case "file":
		return i18n.T("file")
	}
	return t
}

func displayShareSuccess(share shareData) {
	fmt.Println(i18n.T("Share created!"))
	fmt.Println()

	fmt.Printf(i18n.T("Share ID: %s\n"), share.ShareID)
	if share.Title != "" {
		fmt.Printf(i18n.T("Title: %s\n"), share.Title)
	}
	if share.Description != "" {
		fmt.Printf(i18n.T("Description: %s\n"), share.Description)
	}

	shareType := i18n.T("Public")
	if !share.IsPublic {
		shareType = i18n.T("Password Protected")
	}
	fmt.Printf(i18n.T("Type: %s\n"), shareType)

	if share.ExpiresAt > 0 {
		fmt.Printf(i18n.T("Expires: %s\n"), i18n.DateTime(time.Unix(share.ExpiresAt, 0)))
	}

	if share.MaxViews != nil && *share.MaxViews > 0 {
		noun := i18n.T("views")
		if *share.MaxViews == 1 {
			noun = i18n.T("view")
		}
		fmt.Printf(i18n.T("Burn after: %d %s\n"), *share.MaxViews, noun)
	}

	fmt.Println()
	fmt.Println(i18n.T("Share URL:"))
	fmt.Println(share.ShareURL)
}
