package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/briandowns/spinner"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

var (
	trustTTL      string
	trustMax      int
	trustMaxSize  string
	trustPassword string
	trustTitle    string
	trustFrom     string
)

func addTrustYouCommand() {
	trustYouCmd := &cobra.Command{
		Use:   "trustyou",
		Short: i18n.T("Create a link people use to upload files to you from the browser"),
		Long: i18n.L(`Create a request-link that anyone can open in their browser to upload files to you.
No CLI needed on the recipient's side — they just visit the URL.

Examples:
  nk trustyou                          Create link (1 upload, 24h, 5GB max)
    ├ --max 5                           Allow up to 5 uploads
    ├ --ttl 7d                          Link valid for 7 days
    ├ --max-size 200MB                  Limit file size to 200MB
    ├ --password secret                 Require a password to upload
    └ --max 10 --ttl 7d --max-size 1GB  10 uploads, 7-day link, 1GB per file`, `Crear un enlace para que cualquier persona le suba archivos desde su navegador.
Quien lo recibe no necesita instalar nada: sólo abre el enlace.

Ejemplos:
  nk trustyou                          Crear enlace (1 archivo, 24 h, máximo 5 GB)
    ├ --max 5                           Permitir hasta 5 archivos
    ├ --ttl 7d                          Enlace válido por 7 días
    ├ --max-size 200MB                  Limitar cada archivo a 200 MB
    ├ --password secreto                Pedir contraseña para subir
    └ --max 10 --ttl 7d --max-size 1GB  10 archivos, 7 días, 1 GB por archivo`),
		RunE: runTrustYou,
	}

	trustYouCmd.Flags().StringVar(&trustTTL, "ttl", "24h", i18n.T("Link expiration (e.g., 1h, 7d; max 30d)"))
	trustYouCmd.Flags().IntVar(&trustMax, "max", 1, i18n.T("Maximum number of uploads allowed"))
	trustYouCmd.Flags().StringVar(&trustMaxSize, "max-size", "5GB", i18n.T("Maximum file size per upload (e.g., 10MB, 1GB, 5GB)"))
	trustYouCmd.Flags().StringVar(&trustPassword, "password", "", i18n.T("Optional password required to upload"))
	trustYouCmd.Flags().StringVar(&trustTitle, "title", "File upload", i18n.T("Title shown on the upload page"))
	trustYouCmd.Flags().StringVar(&trustFrom, "from", "", i18n.T("Your name/label shown to the uploader (defaults to your account email)"))

	rootCmd.AddCommand(trustYouCmd)
}

func runTrustYou(cmd *cobra.Command, args []string) error {
	// Parse max file size
	maxFileSize, err := parseSize(trustMaxSize)
	if err != nil {
		return fmt.Errorf(i18n.T("invalid --max-size value %q: %w"), trustMaxSize, err)
	}

	// Parse TTL to seconds, then convert to hours (backend expects expiresInHours).
	// The backend caps at 720h (30 days); we enforce the same ceiling.
	ttlSeconds, err := util.ParseTTL(trustTTL)
	if err != nil {
		return fmt.Errorf(i18n.T("invalid --ttl value %q: %w"), trustTTL, err)
	}
	expiresInHours := ttlSeconds / 3600
	if expiresInHours < 1 {
		expiresInHours = 1
	}
	if expiresInHours > 720 {
		expiresInHours = 720
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = i18n.T(" Creating upload link...")
	s.Start()

	body := map[string]interface{}{
		"title":          trustTitle,
		"maxFileSize":    maxFileSize,
		"maxSubmissions": trustMax,
		"expiresInHours": expiresInHours,
	}
	if trustPassword != "" {
		body["password"] = trustPassword
	}
	if trustFrom != "" {
		body["ownerLabel"] = trustFrom
	}

	resp, err := api.Post("/request-links", body)
	s.Stop()

	if err != nil {
		return err
	}

	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		msg := resp.GetString("message")
		if msg == "" {
			msg = resp.GetString("error")
		}
		if msg == "" {
			msg = fmt.Sprintf(i18n.T("unexpected status %d"), resp.StatusCode)
		}
		return fmt.Errorf(i18n.T("failed to create upload link: %s"), msg)
	}

	uploadURL := resp.GetString("url")

	fmt.Println(i18n.T("Upload link created!"))
	fmt.Println()
	fmt.Printf(i18n.T("Upload link:  %s\n"), uploadURL)
	fmt.Printf(i18n.T("Max uploads:  %d\n"), trustMax)
	fmt.Printf(i18n.T("Max file size: %s\n"), util.FormatBytes(maxFileSize))
	fmt.Printf(i18n.T("Expires:      in %dh\n"), expiresInHours)
	if trustPassword != "" {
		fmt.Println(i18n.T("Password:     set"))
	}

	copyToClipboard(uploadURL, i18n.T("Upload link"))

	return nil
}

// parseSize parses a human-readable size string (e.g., "10MB", "1GB", "500KB") to bytes.
func parseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New(i18n.T("empty size string"))
	}

	upper := strings.ToUpper(s)

	// Try suffixes from longest to shortest to avoid ambiguity
	type suffix struct {
		label      string
		multiplier int64
	}
	suffixes := []suffix{
		{"GB", 1024 * 1024 * 1024},
		{"MB", 1024 * 1024},
		{"KB", 1024},
		{"B", 1},
	}

	for _, sfx := range suffixes {
		if strings.HasSuffix(upper, sfx.label) {
			numStr := strings.TrimSpace(s[:len(s)-len(sfx.label)])
			num, err := strconv.ParseFloat(numStr, 64)
			if err != nil {
				return 0, fmt.Errorf(i18n.T("invalid number %q in size %q"), numStr, s)
			}
			if num <= 0 {
				return 0, errors.New(i18n.T("size must be greater than 0"))
			}
			return int64(num * float64(sfx.multiplier)), nil
		}
	}

	return 0, fmt.Errorf(i18n.T("invalid size format %q, use KB, MB, or GB (e.g., 10MB, 1GB)"), s)
}
