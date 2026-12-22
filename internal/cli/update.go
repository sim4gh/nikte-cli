package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/briandowns/spinner"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/i18n"
	"github.com/sim4gh/nikte-cli/internal/upload"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

func addUpdateCommand() {
	updateCmd := &cobra.Command{
		Use:   "update <id> <file>",
		Short: i18n.T("Replace an item's content, keeping its ID and share URL"),
		Long: i18n.L(`Replace an item's content, keeping its ID and share URL

The item keeps its ID — and its share link (share.nikte.co/<id>) if one
exists — but serves the new file's content.

Examples:
  nk u <id> new-version.pdf   Replace item content with a new file
  nk update <id> photo.jpg    Same, long form`, `Reemplazar el contenido de un elemento sin cambiar su ID ni su enlace

El elemento conserva su ID y, si ya lo compartió, su enlace
(share.nikte.co/<id>), pero ahora entrega el archivo nuevo.

Ejemplos:
  nk u <id> version-nueva.pdf  Reemplazar el contenido con otro archivo
  nk update <id> foto.jpg      Lo mismo, con el nombre completo`),
		Aliases: []string{"upd", "u"},
		Args:    cobra.RangeArgs(1, 2),
		RunE:    runUpdate,
	}

	rootCmd.AddCommand(updateCmd)
}

func runUpdate(cmd *cobra.Command, args []string) error {
	id := args[0]

	if len(args) < 2 {
		return errors.New(i18n.T("a file is required. Usage: nk update <id> <file>"))
	}
	filePath := args[1]

	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return fmt.Errorf(i18n.T("cannot read file %q: %w"), filePath, err)
	}
	if fileInfo.IsDir() {
		return fmt.Errorf(i18n.T("%q is a directory. Usage: nk update <id> <file>"), filePath)
	}

	if fileInfo.Size() == 0 {
		return errors.New(i18n.T("cannot upload empty file"))
	}

	if fileInfo.Size() > maxFileSizeBytes {
		return fmt.Errorf(i18n.T("file too large. Maximum size is 10GB, file is %s"), util.FormatBytes(fileInfo.Size()))
	}

	filename := filepath.Base(filePath)
	contentType := upload.GetMimeType(filePath)
	fileSize := fileInfo.Size()

	fmt.Printf(i18n.T("File: %s\n"), filename)
	fmt.Printf(i18n.T("Size: %s\n"), util.FormatBytes(fileSize))
	fmt.Printf(i18n.T("Type: %s\n"), contentType)

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)

	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	// Initialize the replacement upload
	s.Suffix = i18n.T(" Initializing update...")
	s.Start()

	resp, err := api.Post(fmt.Sprintf("/files/%s/update-init", id), map[string]interface{}{
		"filename":    filename,
		"size":        fileSize,
		"contentType": contentType,
	})
	if err != nil {
		s.Stop()
		return err
	}

	if resp.StatusCode == 404 {
		s.Stop()
		return fmt.Errorf(i18n.T("no item found with ID %q. The item may have expired or been deleted"), id)
	}

	if resp.StatusCode != 201 {
		s.Stop()
		return fmt.Errorf(i18n.T("failed to initialize update: %s"), resp.GetString("message"))
	}

	var initResp struct {
		FileID        string `json:"fileId"`
		UploadID      string `json:"uploadId"`
		PresignedUrls []struct {
			PartNumber int    `json:"partNumber"`
			URL        string `json:"url"`
		} `json:"presignedUrls"`
		PartSize int `json:"partSize"`
	}
	if err := resp.Unmarshal(&initResp); err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Printf(i18n.T("Update initialized (ID: %s)\n"), id)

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

	completedParts, err := upload.UploadParts(presignedUrls, file, fileSize, initResp.PartSize, func(completed, total int, completedBytes, totalBytes int64) {
		progress := util.CreateProgressBar(completedBytes, totalBytes, 30)
		s.Suffix = fmt.Sprintf(i18n.T(" Uploading %d/%d parts... %s %s/%s"), completed, total, progress, util.FormatBytes(completedBytes), util.FormatBytes(totalBytes))
	})
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Printf(i18n.T("Uploaded %d parts\n"), totalParts)

	if err := checkUnchanged(file, fileInfo); err != nil {
		return err
	}

	// Complete the update (swaps the new content in, syncs the share)
	s.Suffix = i18n.T(" Finalizing update...")
	s.Start()

	completeResp, err := api.Post(fmt.Sprintf("/files/%s/update-complete", id), map[string]interface{}{
		"uploadId": initResp.UploadID,
		"parts":    completedParts,
	})
	if err != nil {
		s.Stop()
		return err
	}

	if completeResp.StatusCode != 200 {
		s.Stop()
		return fmt.Errorf(i18n.T("failed to complete update: %s"), completeResp.GetString("message"))
	}

	var completeResult struct {
		FileID      string `json:"fileId"`
		Filename    string `json:"filename"`
		ShareSynced bool   `json:"shareSynced"`
		ShareURL    string `json:"shareUrl"`
	}
	if err := completeResp.Unmarshal(&completeResult); err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Printf(i18n.T("Item updated (ID: %s)\n"), id)
	if completeResult.ShareSynced && completeResult.ShareURL != "" {
		fmt.Printf(i18n.T("\nShare URL: %s (same link, new content)\n"), completeResult.ShareURL)
	}

	return nil
}
