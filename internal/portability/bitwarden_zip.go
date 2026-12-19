package portability

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"vanguard/internal/vault"
)

// exportBitwardenZIP packages the vault as an unencrypted Bitwarden-compatible
// ZIP archive containing:
//
//	data.json
//	attachments/<cipherId>/<sanitizedFileName>
//
// Plaintext attachment bytes are fetched on demand through opts.FetchAttachment.
func exportBitwardenZIP(v vault.Vault, opts ExportOptions) ([]byte, ExportStats, error) {
	doc, stats := buildPlainBWDoc(v, opts.IncludeTrash)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	// Map active ciphers by ID to fetch and package attachments.
	cipherByID := make(map[string]vault.Cipher, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if c.Deleted() && !opts.IncludeTrash {
			continue
		}
		cipherByID[c.ID] = c
	}

	// Fetch and write attachments first so any renamed/sanitized names in
	// data.json stay consistent with archive paths.
	for i := range doc.Items {
		item := &doc.Items[i]
		c, ok := cipherByID[item.ID]
		if !ok || len(c.Attachments) == 0 {
			continue
		}
		if opts.FetchAttachment == nil {
			return nil, ExportStats{}, errors.New("attachment fetcher is required for ZIP export")
		}
		dirName := sanitizeZipSegment(c.ID)
		if dirName == "" {
			dirName = fmt.Sprintf("item_%d", i+1)
		}
		usedNames := map[string]int{}
		outAtts := make([]bwExportAttachment, 0, len(c.Attachments))
		for _, att := range c.Attachments {
			plain, err := opts.FetchAttachment(c.ID, att)
			if err != nil {
				return nil, ExportStats{}, fmt.Errorf("download attachment %q: %w", att.FileName, err)
			}
			safeName := uniqueZipFileName(sanitizeZipSegment(att.FileName), usedNames)
			entryPath := "attachments/" + dirName + "/" + safeName
			fw, err := zw.Create(entryPath)
			if err != nil {
				clear(plain)
				return nil, ExportStats{}, err
			}
			_, werr := fw.Write(plain)
			clear(plain)
			if werr != nil {
				return nil, ExportStats{}, werr
			}
			outAtts = append(outAtts, bwExportAttachment{
				ID:       att.ID,
				FileName: safeName,
				Size:     fmt.Sprintf("%d", len(plain)),
				SizeName: att.SizeName,
			})
			stats.ExportedAttachments++
		}
		item.Attachments = outAtts
	}

	jsonBytes, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		_ = zw.Close()
		return nil, ExportStats{}, err
	}
	jsonBytes = append(jsonBytes, '\n')
	defer clear(jsonBytes)

	df, err := zw.Create("data.json")
	if err != nil {
		_ = zw.Close()
		return nil, ExportStats{}, err
	}
	if _, err := df.Write(jsonBytes); err != nil {
		_ = zw.Close()
		return nil, ExportStats{}, err
	}
	if err := zw.Close(); err != nil {
		return nil, ExportStats{}, err
	}
	return buf.Bytes(), stats, nil
}

// parseBitwardenZIP decodes a Bitwarden .zip export (data.json + attachments/).
func parseBitwardenZIP(data []byte) (*ImportBundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ZIP archive", ErrUnsupportedFormat)
	}

	var dataFile *zip.File
	attEntries := map[string]*zip.File{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleanName := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "./")
		if strings.EqualFold(path.Base(cleanName), "data.json") && !strings.Contains(cleanName, "/") {
			dataFile = f
			continue
		}
		if strings.HasPrefix(strings.ToLower(cleanName), "attachments/") {
			attEntries[strings.ToLower(cleanName)] = f
		}
	}
	if dataFile == nil {
		return nil, fmt.Errorf("%w: missing data.json in ZIP archive", ErrUnsupportedFormat)
	}

	rawJSON, err := readZipEntryBounded(dataFile, MaxImportFileBytes)
	if err != nil {
		return nil, err
	}
	var doc bwPlainDoc
	if err := json.Unmarshal(bytes.TrimSpace(stripUTF8BOM(rawJSON)), &doc); err != nil {
		return nil, fmt.Errorf("%w: invalid data.json", ErrUnsupportedFormat)
	}

	bundle, err := convertPlainBWDoc(doc, FormatBitwardenZIP, false, false)
	if err != nil {
		return nil, err
	}

	// Build a list of non-skipped doc items aligned with bundle.Items so we can
	// match each item's attachments against archive paths.
	var keptDocItems []bwExportItem
	for _, it := range doc.Items {
		if it.OrganizationID != nil && *it.OrganizationID != "" {
			continue
		}
		ct := vault.CipherType(it.Type)
		switch ct {
		case vault.TypeLogin, vault.TypeNote, vault.TypeCard, vault.TypeIdentity, vault.TypeSSHKey:
			keptDocItems = append(keptDocItems, it)
		}
	}

	var totalExtracted int64
	for i := 0; i < len(bundle.Items) && i < len(keptDocItems); i++ {
		src := keptDocItems[i]
		if len(src.Attachments) == 0 {
			continue
		}
		idDir := strings.ToLower(sanitizeZipSegment(src.ID))
		nameDir := strings.ToLower(sanitizeZipSegment(src.Name))
		for _, att := range src.Attachments {
			candidates := []string{
				"attachments/" + idDir + "/" + strings.ToLower(att.FileName),
				"attachments/" + idDir + "/" + strings.ToLower(sanitizeZipSegment(att.FileName)),
				"attachments/" + idDir + "/" + strings.ToLower(att.ID),
				"attachments/" + nameDir + "/" + strings.ToLower(att.FileName),
				"attachments/" + nameDir + "/" + strings.ToLower(sanitizeZipSegment(att.FileName)),
			}
			var matched *zip.File
			for _, cand := range candidates {
				if f, ok := attEntries[cand]; ok {
					matched = f
					break
				}
			}
			if matched == nil {
				bundle.Warnings = append(bundle.Warnings, ImportWarning{
					Row:      i + 1,
					ItemName: src.Name,
					Message:  fmt.Sprintf("Attachment %q listed in data.json was not found in archive", att.FileName),
				})
				continue
			}
			rem := int64(MaxImportFileBytes) - totalExtracted
			if rem <= 0 {
				return nil, ErrFileTooLarge
			}
			fileBytes, err := readZipEntryBounded(matched, rem)
			if err != nil {
				return nil, err
			}
			totalExtracted += int64(len(fileBytes))
			fn := strings.TrimSpace(att.FileName)
			if fn == "" {
				fn = path.Base(matched.Name)
			}
			bundle.Items[i].Attachments = append(bundle.Items[i].Attachments, ImportAttachment{
				FileName: fn,
				Data:     fileBytes,
			})
		}
	}
	return bundle, nil
}

func readZipEntryBounded(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrFileTooLarge
	}
	return data, nil
}

func sanitizeZipSegment(name string) string {
	s := strings.TrimSpace(name)
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.Trim(s, ".")
	if s == "" {
		return "file"
	}
	return s
}

func uniqueZipFileName(name string, used map[string]int) string {
	key := strings.ToLower(name)
	n := used[key]
	used[key] = n + 1
	if n == 0 {
		return name
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return fmt.Sprintf("%s_%d%s", stem, n+1, ext)
}
