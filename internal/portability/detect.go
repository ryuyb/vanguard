package portability

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"path"
	"path/filepath"
	"strings"
)

// Detect sniffs the import format from filename hints and file content.
func Detect(filename string, data []byte) (Format, error) {
	if len(data) == 0 {
		return "", ErrUnsupportedFormat
	}
	// ZIP archive magic ("PK\x03\x04") or .1pux / .zip extension.
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	isZipMagic := len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04
	if ext == ".1pux" || ext == ".zip" || isZipMagic {
		if zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
			hasExportData := false
			hasDataJSON := false
			for _, f := range zr.File {
				base := strings.ToLower(path.Base(f.Name))
				switch base {
				case "export.data":
					hasExportData = true
				case "data.json":
					hasDataJSON = true
				}
			}
			if hasExportData {
				return Format1Password1PUX, nil
			}
			if hasDataJSON {
				return FormatBitwardenZIP, nil
			}
		}
		if ext == ".1pux" {
			return Format1Password1PUX, nil
		}
		if ext == ".zip" {
			return FormatBitwardenZIP, nil
		}
		return "", ErrUnsupportedFormat
	}

	clean := bytes.TrimSpace(stripUTF8BOM(data))
	if len(clean) == 0 {
		return "", ErrUnsupportedFormat
	}

	// JSON object check.
	if clean[0] == '{' {
		var probe struct {
			Encrypted *bool            `json:"encrypted"`
			Items     *json.RawMessage `json:"items"`
			Folders   *json.RawMessage `json:"folders"`
			Data      *string          `json:"data"`
		}
		if err := json.Unmarshal(clean, &probe); err == nil {
			if probe.Encrypted != nil && *probe.Encrypted {
				return FormatBitwardenEncryptedJSON, nil
			}
			if probe.Items != nil || probe.Folders != nil || probe.Encrypted != nil {
				return FormatBitwardenJSON, nil
			}
		}
		return "", ErrUnsupportedFormat
	}

	// CSV header sniffing.
	r := csv.NewReader(bytes.NewReader(clean))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil && err != io.EOF {
		return "", ErrUnsupportedFormat
	}
	if len(header) < 2 {
		return "", ErrUnsupportedFormat
	}

	cols := make(map[string]bool, len(header))
	for _, h := range header {
		cols[normalizeHeader(h)] = true
	}

	// Bitwarden CSV: login_username / login_password / login_uri / login_totp
	if cols["login_username"] || cols["login_password"] || cols["login_uri"] ||
		(cols["folder"] && cols["type"] && cols["name"] && cols["notes"]) {
		return FormatBitwardenCSV, nil
	}

	// Firefox CSV: httpRealm / formActionOrigin / timePasswordChanged
	if cols["httprealm"] || cols["formactionorigin"] || cols["timepasswordchanged"] {
		return FormatFirefoxCSV, nil
	}

	// 1Password CSV vs Apple / Safari CSV:
	// 1Password exports include tags/archived/favorite/type or website alongside title/password.
	if cols["title"] && (cols["password"] || cols["username"]) {
		if cols["tags"] || cols["archived"] || cols["favorite"] || cols["type"] || cols["website"] {
			return Format1PasswordCSV, nil
		}
		if cols["url"] && (cols["otpauth"] || cols["notes"]) {
			return FormatAppleCSV, nil
		}
		if cols["url"] {
			return FormatAppleCSV, nil
		}
	}

	// Chrome / Edge / Brave / Arc CSV: name, url, username, password[, note]
	if cols["url"] && cols["username"] && cols["password"] {
		return FormatChromeCSV, nil
	}

	return "", ErrUnsupportedFormat
}

func normalizeHeader(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\uFEFF"))
	s = strings.ToLower(s)
	return s
}

func headerIndexMap(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		key := normalizeHeader(h)
		if key != "" {
			if _, exists := m[key]; !exists {
				m[key] = i
			}
		}
	}
	return m
}

func csvCell(rec []string, idx map[string]int, keys ...string) string {
	for _, k := range keys {
		if i, ok := idx[k]; ok && i >= 0 && i < len(rec) {
			return rec[i]
		}
	}
	return ""
}
