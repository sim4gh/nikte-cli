package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/briandowns/spinner"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/crypto"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

var (
	getOutput  string
	getURL     bool
	getCopy    bool
	getEncPass string
)

func addGetCommand() {
	getCmd := &cobra.Command{
		Use:   "g <id>",
		Short: i18n.T("Get/download item by ID"),
		Long: i18n.L(`Get/download item by ID

Examples:
  nk g <id>                   Download item to current directory
    ├ --url                    Get download URL only
    ├ --copy                   Copy download URL to clipboard
    └ -o ~/Downloads           Save to specific directory`, `Ver o descargar un elemento por su ID

Ejemplos:
  nk g <id>                   Descargar en la carpeta actual
    ├ --url                    Ver sólo el enlace de descarga
    ├ --copy                   Copiar el enlace de descarga
    └ -o ~/Downloads           Guardar en otra carpeta`),
		Aliases: []string{"get"},
		Args:    cobra.ExactArgs(1),
		RunE:    runGet,
	}

	getCmd.Flags().StringVarP(&getOutput, "output", "o", "", i18n.T("Save to specific directory"))
	getCmd.Flags().BoolVar(&getURL, "url", false, i18n.T("Get URL only (do not download)"))
	getCmd.Flags().BoolVarP(&getCopy, "copy", "c", false, i18n.T("Copy download URL to clipboard (do not download)"))
	getCmd.Flags().StringVar(&getEncPass, "enc-pass", "", i18n.T("Passphrase to decrypt an encrypted item (else prompt or NIKTE_PASSPHRASE)"))

	rootCmd.AddCommand(getCmd)
}

func runGet(cmd *cobra.Command, args []string) error {
	id := args[0]
	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = i18n.T(" Fetching item...")
	s.Start()

	// Try as short first (most common)
	if found, err := getAsShort(id, s); found || err != nil {
		return err
	}

	// Try as screenshot
	s.Suffix = i18n.T(" Trying as screenshot...")
	if found, err := getAsScreenshot(id, s); found || err != nil {
		return err
	}

	// Try as file (Pro)
	s.Suffix = i18n.T(" Trying as file...")
	if found, err := getAsFile(id, s); found || err != nil {
		return err
	}

	// Not found anywhere
	s.Stop()
	return fmt.Errorf(i18n.T("no item found with ID %q. The item may have expired or never existed"), id)
}

func getAsShort(id string, s *spinner.Spinner) (bool, error) {
	resp, err := api.Get("/shorts/" + id)
	if err != nil {
		s.Stop()
		return false, err
	}

	if resp.StatusCode != 200 {
		return false, nil
	}

	s.Stop()
	fmt.Println(i18n.T("Item fetched successfully"))

	var result struct {
		Type        string `json:"type"`
		Content     string `json:"content"`
		CreatedAt   string `json:"createdAt"`
		ExpiresAt   int64  `json:"expiresAt"`
		Filename    string `json:"filename"`
		FileSize    int64  `json:"fileSize"`
		ContentType string `json:"contentType"`
		DownloadURL string `json:"downloadUrl"`
	}
	if err := resp.Unmarshal(&result); err != nil {
		return true, err
	}

	fmt.Println()
	fmt.Println(strings.Repeat("=", 60))
	fmt.Printf("ID: %s\n", id)
	fmt.Printf(i18n.T("Type: %s\n"), typeLabel(result.Type))
	if result.CreatedAt != "" {
		fmt.Printf(i18n.T("Created: %s\n"), result.CreatedAt)
	}
	if result.ExpiresAt > 0 {
		fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(result.ExpiresAt))
		fmt.Printf(i18n.T("Expires At: %s\n"), time.Unix(result.ExpiresAt, 0).Format(time.RFC3339))
	}
	fmt.Println(strings.Repeat("=", 60))

	// Handle file type
	if result.Type == "file" {
		fmt.Println()
		fmt.Printf(i18n.T("Filename: %s\n"), result.Filename)
		fmt.Printf(i18n.T("Size: %s\n"), util.FormatBytes(result.FileSize))
		fmt.Printf(i18n.T("Content-Type: %s\n"), result.ContentType)
		fmt.Println()

		return true, handleFileDownload(result.DownloadURL, result.Filename)
	}

	// Handle text type — transparently decrypt client-side encrypted shorts.
	content := result.Content
	if crypto.IsEncryptedText(content) {
		fmt.Println(i18n.T("\nThis item is encrypted."))
		pass, err := resolvePassphrase(getEncPass, false)
		if err != nil {
			return true, err
		}
		decrypted, err := crypto.DecryptText(pass, content)
		if err != nil {
			return true, err
		}
		content = decrypted
	}

	fmt.Println()
	fmt.Println(content)
	fmt.Println()

	// Copy content to clipboard
	if err := clipboard.WriteAll(content); err == nil {
		fmt.Println(i18n.T("(Content copied to clipboard)"))
	}

	return true, nil
}

func getAsScreenshot(id string, s *spinner.Spinner) (bool, error) {
	resp, err := api.Get("/screenshots/" + id)
	if err != nil {
		s.Stop()
		return false, err
	}

	if resp.StatusCode != 200 {
		return false, nil
	}

	s.Stop()
	fmt.Println(i18n.T("Screenshot fetched successfully"))

	var result struct {
		DownloadURL string `json:"downloadUrl"`
		ExpiresAt   int64  `json:"expiresAt"`
		ContentType string `json:"contentType"`
	}
	if err := resp.Unmarshal(&result); err != nil {
		return true, err
	}

	fmt.Println()
	fmt.Println(strings.Repeat("=", 60))
	fmt.Printf("ID: %s\n", id)
	fmt.Println(i18n.T("Type: Screenshot"))
	if result.ExpiresAt > 0 {
		fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(result.ExpiresAt))
	}
	fmt.Println(strings.Repeat("=", 60))
	fmt.Println()

	// Determine filename
	ext := "png"
	if strings.Contains(result.ContentType, "jpeg") || strings.Contains(result.ContentType, "jpg") {
		ext = "jpg"
	}
	filename := fmt.Sprintf("screenshot-%s.%s", id, ext)

	return true, handleFileDownload(result.DownloadURL, filename)
}

func getAsFile(id string, s *spinner.Spinner) (bool, error) {
	resp, err := api.Get("/files/" + id)
	if err != nil {
		s.Stop()
		return false, err
	}

	if resp.StatusCode != 200 {
		return false, nil
	}

	s.Stop()
	fmt.Println(i18n.T("File fetched successfully"))

	var result struct {
		Filename    string `json:"filename"`
		Size        int64  `json:"size"`
		ContentType string `json:"contentType"`
		DownloadURL string `json:"downloadUrl"`
		Description string `json:"description"`
		ExpiresAt   int64  `json:"expiresAt"`
	}
	if err := resp.Unmarshal(&result); err != nil {
		return true, err
	}

	fmt.Println()
	fmt.Println(strings.Repeat("=", 60))
	fmt.Printf("ID: %s\n", id)
	fmt.Println(i18n.T("Type: File (Pro)"))
	fmt.Printf(i18n.T("Filename: %s\n"), result.Filename)
	fmt.Printf(i18n.T("Size: %s\n"), util.FormatBytes(result.Size))
	fmt.Printf(i18n.T("Content-Type: %s\n"), result.ContentType)
	if result.Description != "" {
		fmt.Printf(i18n.T("Description: %s\n"), result.Description)
	}
	if result.ExpiresAt > 0 {
		fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(result.ExpiresAt))
	} else {
		fmt.Println(i18n.T("Expires: never (permanent)"))
	}
	fmt.Println(strings.Repeat("=", 60))
	fmt.Println()

	return true, handleFileDownload(result.DownloadURL, result.Filename)
}

func handleFileDownload(downloadURL, filename string) error {
	// If --copy flag, copy URL to clipboard and return
	if getCopy {
		if err := clipboard.WriteAll(downloadURL); err != nil {
			fmt.Println(i18n.T("Failed to copy URL to clipboard"))
			fmt.Println(i18n.T("Download URL:"), downloadURL)
		} else {
			fmt.Println(i18n.T("Download URL copied to clipboard"))
		}
		return nil
	}

	// If --url flag, just show URL
	if getURL {
		fmt.Println(i18n.T("Download URL (valid for 1 hour):"))
		fmt.Println(downloadURL)
		if err := clipboard.WriteAll(downloadURL); err == nil {
			fmt.Println(i18n.T("\n(URL copied to clipboard)"))
		}
		return nil
	}

	// Download the file
	outputPath := filename
	if getOutput != "" {
		outputPath = filepath.Join(getOutput, filename)
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = fmt.Sprintf(i18n.T(" Downloading %s..."), filename)
	s.Start()

	if err := downloadFile(downloadURL, outputPath); err != nil {
		s.Stop()
		fmt.Println()
		fmt.Println(i18n.T("Download URL (valid for 1 hour):"))
		fmt.Println(downloadURL)
		if err := clipboard.WriteAll(downloadURL); err == nil {
			fmt.Println(i18n.T("(Download URL copied to clipboard)"))
		}
		return fmt.Errorf(i18n.T("download failed: %w"), err)
	}

	s.Stop()
	fmt.Printf(i18n.T("Downloaded: %s\n"), outputPath)

	// Transparently decrypt client-side encrypted files (marked by the .nkenc
	// suffix and a magic header).
	if strings.HasSuffix(outputPath, crypto.FileSuffix) {
		if err := decryptDownloadedFile(outputPath); err != nil {
			return err
		}
	}

	return nil
}

// decryptDownloadedFile decrypts an encrypted file in place: it reads the
// downloaded ciphertext, prompts for the passphrase, writes the plaintext to the
// path with the .nkenc suffix stripped, and removes the ciphertext file.
func decryptDownloadedFile(encPath string) error {
	data, err := os.ReadFile(encPath)
	if err != nil {
		return err
	}
	if !crypto.IsEncryptedBytes(data) {
		// Suffix present but not actually our format — leave as-is.
		return nil
	}

	fmt.Println(i18n.T("This file is encrypted."))
	pass, err := resolvePassphrase(getEncPass, false)
	if err != nil {
		return err
	}
	plaintext, err := crypto.DecryptBytes(pass, data)
	if err != nil {
		return err
	}

	outPath := strings.TrimSuffix(encPath, crypto.FileSuffix)
	if err := os.WriteFile(outPath, plaintext, 0o600); err != nil {
		return err
	}
	_ = os.Remove(encPath)
	fmt.Printf(i18n.T("Decrypted: %s\n"), outPath)
	return nil
}

// downloadBytes fetches a URL into memory. Used when bytes are needed in-process
// (e.g. forwarding a nikte item over WhatsApp) rather than written to disk.
func downloadBytes(url string) ([]byte, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf(i18n.T("download failed with status %d"), resp.StatusCode)
	}

	return io.ReadAll(resp.Body)
}

func downloadFile(url, outputPath string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf(i18n.T("download failed with status %d"), resp.StatusCode)
	}

	// Create output file
	out, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	return err
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func typeLabel(itemType string) string {
	switch itemType {
	case "text":
		return i18n.T("Text")
	case "file":
		return i18n.T("File")
	}
	return capitalize(itemType)
}
