package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/briandowns/spinner"
	"github.com/sim4gh/nikte-cli/internal/api"
	"github.com/sim4gh/nikte-cli/internal/upload"
	"github.com/sim4gh/nikte-cli/internal/util"
	"github.com/spf13/cobra"
)

func addUpdateCommand() {
	updateCmd := &cobra.Command{
		Use:   "update <id> <file>",
		Short: "Replace an item's content, keeping its ID and share URL",
		Long: `Replace an item's content, keeping its ID and share URL

The item keeps its ID — and its share link (share.nikte.co/<id>) if one
exists — but serves the new file's content.

Examples:
  nk u <id> new-version.pdf   Replace item content with a new file
  nk update <id> photo.jpg    Same, long form`,
		Aliases: []string{"upd", "u"},
		Args:    cobra.RangeArgs(1, 2),
		RunE:    runUpdate,
	}

	rootCmd.AddCommand(updateCmd)
}

func runUpdate(cmd *cobra.Command, args []string) error {
	id := args[0]

	if len(args) < 2 {
		return fmt.Errorf("a file is required. Usage: nk update <id> <file>")
	}
	filePath := args[1]

	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return fmt.Errorf("cannot read file %q: %w", filePath, err)
	}
	if fileInfo.IsDir() {
		return fmt.Errorf("%q is a directory. Usage: nk update <id> <file>", filePath)
	}

	if fileInfo.Size() == 0 {
		return fmt.Errorf("cannot upload empty file")
	}

	if fileInfo.Size() > maxFileSizeBytes {
		return fmt.Errorf("file too large. Maximum size is 10GB, file is %s", util.FormatBytes(fileInfo.Size()))
	}

	filename := filepath.Base(filePath)
	contentType := upload.GetMimeType(filePath)
	fileSize := fileInfo.Size()

	fmt.Printf("File: %s\n", filename)
	fmt.Printf("Size: %s\n", util.FormatBytes(fileSize))
	fmt.Printf("Type: %s\n", contentType)

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = " Reading file..."
	s.Start()

	fileData, err := os.ReadFile(filePath)
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Println("File read successfully")

	// Initialize the replacement upload
	s.Suffix = " Initializing update..."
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
		return fmt.Errorf("no item found with ID %q. The item may have expired or been deleted", id)
	}

	if resp.StatusCode != 201 {
		s.Stop()
		return fmt.Errorf("failed to initialize update: %s", resp.GetString("message"))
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
	fmt.Printf("Update initialized (ID: %s)\n", id)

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
	s.Suffix = fmt.Sprintf(" Uploading 0/%d parts...", totalParts)
	s.Start()

	completedParts, err := upload.UploadParts(presignedUrls, fileData, initResp.PartSize, func(completed, total int, completedBytes, totalBytes int64) {
		progress := util.CreateProgressBar(completedBytes, totalBytes, 30)
		s.Suffix = fmt.Sprintf(" Uploading %d/%d parts... %s %s/%s", completed, total, progress, util.FormatBytes(completedBytes), util.FormatBytes(totalBytes))
	})
	if err != nil {
		s.Stop()
		return err
	}

	s.Stop()
	fmt.Printf("Uploaded %d parts\n", totalParts)

	// Complete the update (swaps the new content in, syncs the share)
	s.Suffix = " Finalizing update..."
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
		return fmt.Errorf("failed to complete update: %s", completeResp.GetString("message"))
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
	fmt.Printf("Item updated (ID: %s)\n", id)
	if completeResult.ShareSynced && completeResult.ShareURL != "" {
		fmt.Printf("\nShare URL: %s (same link, new content)\n", completeResult.ShareURL)
	}

	return nil
}
