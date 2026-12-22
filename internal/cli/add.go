package cli

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/briandowns/spinner"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/crypto"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/sim4gh/nikte-cli/internal/platform"
	"github.com/sim4gh/nikte-cli/internal/upload"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

var (
	addPermanent  bool
	addTTL        string
	addPublic     bool
	addPassword   string
	addTitle      string
	addDesc       string
	addWindow     bool
	addFullscreen bool
	addWatch      string
	addQR         bool
	addMaxViews   int
	addEncrypt    bool
	addEncPass    string
	addAsText     bool
)

const (
	maxTextSizeBytes = 360 * 1024              // 360KB for text
	maxFileSizeBytes = 10 * 1024 * 1024 * 1024 // 10GB for files
	defaultTTL       = "24h"
)

func addAddCommand() {
	addCmd := &cobra.Command{
		Use:   "a [input]",
		Short: i18n.T("Add item from clipboard, screenshot, file, or text"),
		Long: i18n.L(`Add item from clipboard, screenshot, file, or text

Examples:
  nk a                        Add from clipboard (text or image)
    ├ sc                       Take screenshot (macOS)
    ├ sc --watch               Continuous screenshot mode
    ├ sc --watch 5             Auto-capture every 5 seconds
    ├ document.pdf             Add file from path
    ├ "Hello world"            Add text content
    ├ --permanent              Add with no expiration
    └ photo.jpg --public       Add and share`, `Subir desde el portapapeles, una captura, un archivo o un texto

Ejemplos:
  nk a                        Subir el portapapeles (texto o imagen)
    ├ sc                       Tomar una captura (macOS)
    ├ sc --watch               Capturas continuas
    ├ sc --watch 5             Una captura cada 5 segundos
    ├ documento.pdf            Subir un archivo
    ├ "Hola mundo"             Subir un texto
    ├ --permanent              Subir sin vencimiento
    └ foto.jpg --public        Subir y compartir`),
		Aliases: []string{"add"},
		Args:    maxOneInput,
		RunE:    runAdd,
	}

	addCmd.Flags().BoolVar(&addPermanent, "permanent", false, i18n.T("Keep forever (default: 24h TTL)"))
	addCmd.Flags().StringVar(&addTTL, "ttl", defaultTTL, i18n.T("Custom TTL (e.g., 1h, 7d)"))
	addCmd.Flags().BoolVarP(&addPublic, "public", "p", false, i18n.T("Create public share on add (Pro)"))
	addCmd.Flags().StringVar(&addPassword, "password", "", i18n.T("Password-protected share (Pro)"))
	addCmd.Flags().StringVar(&addTitle, "title", "", i18n.T("Share title for social previews (with --public)"))
	addCmd.Flags().StringVar(&addDesc, "desc", "", i18n.T("Share description for social previews (with --public)"))
	addCmd.Flags().BoolVarP(&addWindow, "window", "w", false, i18n.T("Capture specific window (for screenshot)"))
	addCmd.Flags().BoolVarP(&addFullscreen, "fullscreen", "f", false, i18n.T("Capture full screen (for screenshot)"))
	addCmd.Flags().StringVar(&addWatch, "watch", "", i18n.T("Continuous screenshot mode (optional: interval in seconds)"))
	addCmd.Flags().BoolVar(&addQR, "qr", false, i18n.T("Print a scannable QR code of the share URL (with --public/--password)"))
	addCmd.Flags().IntVar(&addMaxViews, "max-views", 0, i18n.T("Burn-after-read: delete the share after N views (with --public/--password)"))
	addCmd.Flags().BoolVarP(&addEncrypt, "encrypt", "e", false, i18n.T("Encrypt client-side before upload (zero-knowledge; server never sees plaintext)"))
	addCmd.Flags().StringVar(&addEncPass, "enc-pass", "", i18n.T("Encryption passphrase (else prompt or NIKTE_PASSPHRASE)"))

	addCmd.Flags().BoolVar(&addAsText, "text", false, i18n.T("Treat the input as text even if it looks like a file path"))

	rootCmd.AddCommand(addCmd)
}

func runAdd(cmd *cobra.Command, args []string) error {
	var input string
	if len(args) > 0 {
		input = args[0]
		// An empty argument is usually an unset variable, not a request to
		// upload (or publish) whatever is in the clipboard.
		if strings.TrimSpace(input) == "" {
			return errors.New(i18n.T("the input is empty. To add the clipboard, use nk a without arguments"))
		}
	}

	if err := validateAddFlags(); err != nil {
		return err
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)

	if addAsText {
		if input == "" {
			return errors.New(i18n.T("--text needs the text to add. Usage: nk a --text \"content\""))
		}
		return handleTextContent(input, s)
	}

	// Case 1: Screenshot command "nk a sc"
	if input == "sc" {
		return handleScreenshot(s)
	}

	// Case 2: File path provided
	if input != "" {
		fileInfo, err := os.Stat(input)
		switch {
		case err == nil && fileInfo.IsDir() && addEncrypt:
			// The input may be the secret itself: do not print it.
			return errors.New(i18n.T("the input is a folder. Compress it first and upload the .zip. If it is text, add --text"))
		case err == nil && fileInfo.IsDir():
			return fmt.Errorf(i18n.T("%q is a folder. Compress it first and upload the .zip"), input)
		case err == nil:
			return handleFileUpload(input, s)
		case looksLikePath(input) && addEncrypt:
			// The input may be the secret itself: do not print it.
			return errors.New(i18n.T("the input looks like a file path, but no such file exists. If it is text, add --text"))
		case looksLikePath(input) && !errors.Is(err, os.ErrNotExist):
			return fmt.Errorf(i18n.T("cannot read the file: %w"), err)
		case looksLikePath(input):
			return fmt.Errorf(i18n.T("file %q not found. To add it as text, use: nk a --text %q"), input, input)
		}
	}

	// Case 3: Direct text content provided
	if input != "" {
		return handleTextContent(input, s)
	}

	// Case 4: No input - read from clipboard
	return handleClipboard(s)
}

func handleScreenshot(s *spinner.Spinner) error {
	if !platform.IsScreenshotSupported() {
		return fmt.Errorf("screenshot capture is only supported on macOS")
	}

	// Check for watch mode
	if addWatch != "" {
		return handleWatchMode(s)
	}

	fmt.Println("Select area for screenshot...")
	imageData, err := platform.CaptureScreenshot(addWindow, addFullscreen)
	if err != nil {
		return err
	}
	if imageData == nil {
		fmt.Println("Screenshot cancelled")
		return nil
	}

	s.Suffix = " Uploading screenshot..."
	s.Start()
	return uploadImage(imageData, s, "screenshot")
}

func handleWatchMode(s *spinner.Spinner) error {
	// Simplified watch mode - just capture once for now
	fmt.Println("Watch mode not yet implemented in Go version")
	return nil
}

func handleFileUpload(filePath string, s *spinner.Spinner) error {
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return err
	}

	if fileInfo.Size() == 0 {
		return errors.New(i18n.T("cannot upload empty file"))
	}

	if fileInfo.Size() > maxFileSizeBytes {
		return fmt.Errorf(i18n.T("file too large. Maximum size is 10GB, file is %s"), util.FormatBytes(fileInfo.Size()))
	}

	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	return uploadContent(filepath.Base(filePath), upload.GetMimeType(filePath), file, fileInfo.Size(), s, func() error {
		return checkUnchanged(file, fileInfo)
	})
}

// checkUnchanged fails if the file was written to since before was read: its
// parts are read as they are sent, so they could belong to different versions.
func checkUnchanged(file *os.File, before os.FileInfo) error {
	now, err := file.Stat()
	if err != nil {
		return err
	}
	if now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime()) {
		return errors.New(i18n.T("the file changed while it was being uploaded. Nothing was saved; try again"))
	}
	return nil
}

// uploadContent uploads src as a file item. verify runs after the parts are sent
// and before the item is saved.
func uploadContent(filename, contentType string, src io.ReaderAt, fileSize int64, s *spinner.Spinner, verify func() error) error {
	ttlSeconds := calculateTTL(true)

	fmt.Printf(i18n.T("File: %s\n"), filename)
	fmt.Printf(i18n.T("Size: %s\n"), util.FormatBytes(fileSize))
	fmt.Printf(i18n.T("Type: %s\n"), contentType)

	// Client-side encryption: encrypt the bytes before upload. The ciphertext is
	// self-describing and the filename is marked so `nk g` can decrypt it back.
	if addEncrypt {
		pass, err := resolvePassphrase(addEncPass, true)
		if err != nil {
			return err
		}
		fileData, err := io.ReadAll(io.NewSectionReader(src, 0, fileSize))
		if err != nil {
			return err
		}
		enc, err := crypto.EncryptBytes(pass, fileData)
		if err != nil {
			return fmt.Errorf(i18n.T("encryption failed: %w"), err)
		}
		src = bytes.NewReader(enc)
		filename += crypto.FileSuffix
		contentType = "application/octet-stream"
		fileSize = int64(len(enc))
		fmt.Printf(i18n.T("Encrypted: %s (%s)\n"), filename, util.FormatBytes(fileSize))
	}

	// Initialize multipart upload
	s.Suffix = i18n.T(" Initializing upload...")
	s.Start()

	initBody := map[string]interface{}{
		"filename":    filename,
		"contentType": contentType,
		"fileSize":    fileSize,
	}
	if addPermanent {
		initBody["ttl"] = "permanent"
	} else if ttlSeconds > 0 {
		initBody["ttl"] = fmt.Sprintf("%ds", ttlSeconds)
	}

	resp, err := api.Post("/shorts/file/init", initBody)
	if err != nil {
		s.Stop()
		return err
	}

	if resp.StatusCode != 201 {
		s.Stop()
		return fmt.Errorf(i18n.T("failed to initialize upload: %s"), resp.GetString("message"))
	}

	var initResp struct {
		ShortID       string `json:"shortId"`
		PresignedUrls []struct {
			PartNumber int    `json:"partNumber"`
			URL        string `json:"url"`
		} `json:"presignedUrls"`
		PartSize  int   `json:"partSize"`
		ExpiresAt int64 `json:"expiresAt"`
	}
	if err := resp.Unmarshal(&initResp); err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Printf(i18n.T("Upload initialized (ID: %s)\n"), initResp.ShortID)

	// Convert presigned URLs to upload.PresignedURL type
	presignedUrls := make([]upload.PresignedURL, len(initResp.PresignedUrls))
	for i, pu := range initResp.PresignedUrls {
		presignedUrls[i] = upload.PresignedURL{
			PartNumber: pu.PartNumber,
			URL:        pu.URL,
		}
	}

	// Upload parts
	totalParts := len(presignedUrls)
	s.Suffix = fmt.Sprintf(i18n.T(" Uploading 0/%d parts..."), totalParts)
	s.Start()

	completedParts, err := upload.UploadParts(presignedUrls, src, fileSize, initResp.PartSize, func(completed, total int, completedBytes, totalBytes int64) {
		progress := util.CreateProgressBar(completedBytes, totalBytes, 30)
		s.Suffix = fmt.Sprintf(i18n.T(" Uploading %d/%d parts... %s %s/%s"), completed, total, progress, util.FormatBytes(completedBytes), util.FormatBytes(totalBytes))
	})
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Printf(i18n.T("Uploaded %d parts\n"), totalParts)

	if err := verify(); err != nil {
		return err
	}

	// Complete multipart upload
	s.Suffix = i18n.T(" Finalizing upload...")
	s.Start()

	completeResp, err := api.Post("/shorts/file/complete", map[string]interface{}{
		"shortId": initResp.ShortID,
		"parts":   completedParts,
	})
	if err != nil {
		s.Stop()
		return err
	}

	if completeResp.StatusCode != 200 {
		s.Stop()
		return fmt.Errorf(i18n.T("failed to complete upload: %s"), completeResp.GetString("message"))
	}

	s.Stop()
	fmt.Println(i18n.T("Upload complete!"))
	fmt.Println()
	fmt.Printf("ID: %s\n", initResp.ShortID)
	if initResp.ExpiresAt > 0 {
		fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(initResp.ExpiresAt))
	} else {
		fmt.Println(i18n.T("Expires: never (permanent)"))
	}

	// Copy ID to clipboard
	copyToClipboard(initResp.ShortID, "ID")

	// Handle sharing if requested
	if addPublic || addPassword != "" {
		return createShare(initResp.ShortID, "short")
	}

	return nil
}

func handleTextContent(content string, s *spinner.Spinner) error {
	contentBytes := len(content)
	if contentBytes > maxTextSizeBytes {
		return fmt.Errorf(i18n.T("content exceeds maximum size of %dKB (current: %.2fKB)"),
			maxTextSizeBytes/1024, float64(contentBytes)/1024)
	}

	s.Suffix = i18n.T(" Creating item...")
	s.Start()

	return uploadTextContent(content, s)
}

func handleClipboard(s *spinner.Spinner) error {
	s.Suffix = i18n.T(" Reading clipboard...")
	s.Start()

	// Check for image first (macOS only)
	if platform.IsScreenshotSupported() {
		if platform.ClipboardHasImage() {
			imageData, err := platform.GetClipboardImage()
			if err == nil && imageData != nil {
				s.Stop()
				fmt.Println(i18n.T("Clipboard image read successfully"))
				uploadSpinner := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
				uploadSpinner.Suffix = i18n.T(" Uploading image...")
				uploadSpinner.Start()
				return uploadImage(imageData, uploadSpinner, "clipboard")
			}
		}
	}

	// Try to read text from clipboard
	text, err := clipboard.ReadAll()
	if err != nil {
		s.Stop()
		return fmt.Errorf(i18n.T("failed to read clipboard: %w"), err)
	}

	if text == "" {
		s.Stop()
		return errors.New(i18n.T("clipboard is empty. Hint: Copy some text or an image to clipboard first"))
	}

	s.Stop()
	fmt.Println(i18n.T("Clipboard content read successfully"))

	createSpinner := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	createSpinner.Suffix = i18n.T(" Creating item...")
	createSpinner.Start()

	return uploadTextContent(text, createSpinner)
}

func uploadTextContent(content string, s *spinner.Spinner) error {
	// Client-side encryption: replace content with a self-describing ciphertext
	// blob before it ever leaves the machine.
	if addEncrypt {
		s.Stop()
		pass, err := resolvePassphrase(addEncPass, true)
		if err != nil {
			return err
		}
		enc, err := crypto.EncryptText(pass, content)
		if err != nil {
			return fmt.Errorf(i18n.T("encryption failed: %w"), err)
		}
		content = enc
		s.Start()
	}

	ttlSeconds := calculateTTL(false)

	body := map[string]interface{}{
		"content": content,
	}
	if addPermanent {
		body["ttl"] = 0
	} else if ttlSeconds > 0 {
		body["ttl"] = ttlSeconds
	}

	resp, err := api.Post("/shorts", body)
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()

	if resp.StatusCode == 201 {
		fmt.Println(i18n.T("Item created successfully"))

		var result struct {
			ShortID   string `json:"shortId"`
			ExpiresAt int64  `json:"expiresAt"`
		}
		if err := resp.Unmarshal(&result); err != nil {
			return err
		}

		fmt.Printf("\nID: %s\n", result.ShortID)
		if result.ExpiresAt > 0 {
			fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(result.ExpiresAt))
		} else {
			fmt.Println(i18n.T("Expires: never (permanent)"))
		}

		copyToClipboard(result.ShortID, "ID")

		// Handle sharing if requested
		if addPublic || addPassword != "" {
			return createShare(result.ShortID, "short")
		}

		return nil
	}

	if resp.StatusCode == 413 {
		return fmt.Errorf(i18n.T("content too large: %s"), resp.GetString("message"))
	}

	return fmt.Errorf(i18n.T("failed to create item: %s"), resp.GetString("message"))
}

func uploadImage(imageData []byte, s *spinner.Spinner, source string) error {
	// The screenshots endpoint can neither share nor hold encrypted content, so
	// those images go through the file upload flow.
	if addEncrypt || addPublic || addPassword != "" {
		s.Stop()
		return uploadImageAsFile(imageData, source)
	}

	ttlSeconds := calculateTTL(true)
	base64Data := base64.StdEncoding.EncodeToString(imageData)

	body := map[string]interface{}{
		"contentType": "image/png",
		"data":        base64Data,
	}
	if addPermanent {
		body["ttl"] = "permanent"
	} else if ttlSeconds > 0 {
		body["ttl"] = fmt.Sprintf("%ds", ttlSeconds)
	} else {
		body["ttl"] = "24h"
	}

	resp, err := api.Post("/screenshots", body)
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()

	if resp.StatusCode == 201 {
		fmt.Println(i18n.T("Image uploaded successfully"))

		var result struct {
			ScreenshotID string `json:"screenshotId"`
			ExpiresAt    int64  `json:"expiresAt"`
		}
		if err := resp.Unmarshal(&result); err != nil {
			return err
		}

		// Get the download URL
		urlResp, err := api.Get(fmt.Sprintf("/screenshots/%s", result.ScreenshotID))
		if err == nil && urlResp.StatusCode == 200 {
			var urlResult struct {
				DownloadURL string `json:"downloadUrl"`
			}
			if err := urlResp.Unmarshal(&urlResult); err == nil {
				fmt.Printf("\nID: %s\n", result.ScreenshotID)
				fmt.Printf("URL: %s\n", urlResult.DownloadURL)
				if result.ExpiresAt > 0 {
					fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(result.ExpiresAt))
				}

				copyToClipboard(urlResult.DownloadURL, "URL")
			}
		} else {
			fmt.Printf("\nID: %s\n", result.ScreenshotID)
			if result.ExpiresAt > 0 {
				fmt.Printf(i18n.T("Expires: %s\n"), util.FormatExpiryTime(result.ExpiresAt))
			}
		}

		return nil
	}

	if resp.StatusCode == 413 {
		return fmt.Errorf(i18n.T("image too large: %s"), resp.GetString("message"))
	}

	return fmt.Errorf(i18n.T("failed to upload image: %s"), resp.GetString("message"))
}

func uploadImageAsFile(imageData []byte, source string) error {
	filename := fmt.Sprintf("%s-%s.png", source, time.Now().Format("20060102-150405"))
	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	return uploadContent(filename, "image/png", bytes.NewReader(imageData), int64(len(imageData)), s, func() error { return nil })
}

// maxOneInput rejects extra arguments instead of silently ignoring them.
func maxOneInput(cmd *cobra.Command, args []string) error {
	if len(args) > 1 {
		return fmt.Errorf(i18n.T("only one item can be added at a time, got %d. Quote text that has spaces, or compress several files into a .zip"), len(args))
	}
	return nil
}

// looksLikePath reports whether input was probably meant as a file path, so a
// mistyped path is not uploaded (or published) as text.
func looksLikePath(input string) bool {
	if strings.ContainsAny(input, "\n\r") || strings.Contains(input, "://") {
		return false
	}
	for _, prefix := range []string{"/", "./", "../", "~/"} {
		if strings.HasPrefix(input, prefix) {
			return true
		}
	}
	if !strings.ContainsAny(input, " \t") && (strings.Contains(input, "/") || strings.HasPrefix(input, ".")) {
		return true
	}
	return pathExtension.MatchString(input)
}

// pathExtension matches a trailing file extension: a dot and up to 5
// alphanumerics that include a letter.
var pathExtension = regexp.MustCompile(`[^\s.]\.([A-Za-z][A-Za-z0-9]{0,4}|[0-9][A-Za-z][A-Za-z0-9]{0,3})$`)

// validateAddFlags checks the flags shared by nk a, nk c and nk sc.
func validateAddFlags() error {
	// Encryption is for private at-rest storage: a public/password share of an
	// encrypted item would only expose unusable ciphertext to the recipient (it's
	// not their account, so they can't `nk g` to decrypt). Refuse the combination.
	if addEncrypt && (addPublic || addPassword != "") {
		return errors.New(i18n.T(`--encrypt cannot be combined with --public/--password

Encrypted items are private (only you can decrypt them with your passphrase).
To share a secret, use a password-protected or burn-after-read share instead:
  nk a "secret" --public --max-views 1
  nk sh <id> --password <pw>`))
	}

	return validateAddTTL()
}

func validateAddTTL() error {
	if _, err := util.ParseTTL(addTTL); err != nil {
		return fmt.Errorf(i18n.T("invalid --ttl value %q: %w"), addTTL, err)
	}
	return nil
}

// permanentShareDays is how long the link of a permanent item lives; the
// backend always sets an expiration on shares.
const permanentShareDays = 3650

// addShareDays makes a link live at least as long as the item it points to.
func addShareDays() int {
	if addPermanent {
		return permanentShareDays
	}
	return max(1, (calculateTTL(true)+86400-1)/86400)
}

func calculateTTL(isFile bool) int {
	if addPermanent {
		return 0
	}

	ttlString := addTTL
	if ttlString == "" {
		ttlString = defaultTTL
	}

	ttlSeconds, err := util.ParseTTL(ttlString)
	if err != nil {
		ttlSeconds = 24 * 3600 // Default to 24h
	}

	return ttlSeconds
}

func createShare(itemID, itemType string) error {
	fmt.Println(i18n.T("\nCreating share link..."))
	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = i18n.T(" Creating share...")
	s.Start()

	endpoint := fmt.Sprintf("/shorts/%s/share", itemID)
	if itemType == "screenshot" {
		endpoint = fmt.Sprintf("/screenshots/%s/share", itemID)
	}

	body := map[string]interface{}{
		"isPublic":      addPublic || addPassword == "",
		"expiresInDays": addShareDays(),
	}
	if addPassword != "" {
		body["password"] = addPassword
	}
	if addTitle != "" {
		body["title"] = addTitle
	}
	if addDesc != "" {
		body["description"] = addDesc
	}
	if addMaxViews > 0 {
		body["maxViews"] = addMaxViews
	}

	resp, err := api.Post(endpoint, body)
	if err != nil {
		s.Stop()
		return fmt.Errorf(i18n.T("failed to create share: %w"), err)
	}

	s.Stop()

	if resp.StatusCode == 200 || resp.StatusCode == 201 {
		fmt.Println(i18n.T("Share link created!"))

		var shareResult struct {
			ShareURL string `json:"shareUrl"`
			URL      string `json:"url"`
		}
		if err := resp.Unmarshal(&shareResult); err == nil {
			shareURL := shareResult.ShareURL
			if shareURL == "" {
				shareURL = shareResult.URL
			}
			if shareURL != "" {
				fmt.Printf(i18n.T("\nShare URL: %s\n"), shareURL)
				copyToClipboard(shareURL, i18n.T("Share URL"))
				if addQR {
					printQR(shareURL)
				}
			}
		}
		return nil
	}

	return fmt.Errorf(i18n.T("failed to create share: %s"), resp.GetString("message"))
}

func copyToClipboard(text, label string) {
	if err := clipboard.WriteAll(text); err == nil {
		fmt.Printf(i18n.T("\n(%s copied to clipboard)\n"), label)
	}
}
