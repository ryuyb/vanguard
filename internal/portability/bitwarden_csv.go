package portability

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"vanguard/internal/vault"
)

var bwCSVHeader = []string{
	"folder",
	"favorite",
	"type",
	"name",
	"notes",
	"fields",
	"reprompt",
	"login_uri",
	"login_username",
	"login_password",
	"login_totp",
}

func exportBitwardenCSV(v vault.Vault, opts ExportOptions) ([]byte, ExportStats, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(bwCSVHeader); err != nil {
		return nil, ExportStats{}, err
	}

	folderNames := make(map[string]string, len(v.Folders))
	usedFolders := make(map[string]bool)
	for _, f := range v.Folders {
		folderNames[f.ID] = f.Name
	}

	var stats ExportStats
	for _, c := range v.Ciphers {
		if c.Deleted() && !opts.IncludeTrash {
			continue
		}
		stats.TotalCiphers++
		if c.ReadOnly() || !c.CanViewPassword() {
			stats.SkippedCiphers++
			continue
		}
		var typStr string
		switch c.Type {
		case vault.TypeLogin:
			typStr = "login"
		case vault.TypeNote:
			typStr = "note"
		default:
			stats.SkippedCiphers++
			continue
		}

		folder := folderNames[c.FolderID]
		if folder != "" {
			usedFolders[folder] = true
		}
		fav := ""
		if c.Favorite {
			fav = "1"
		}
		reprompt := "0"
		if c.Reprompt != 0 {
			reprompt = strconv.Itoa(c.Reprompt)
		}

		var fieldsLines []string
		for _, f := range c.Fields {
			fieldsLines = append(fieldsLines, fmt.Sprintf("%s: %s", f.Name, f.Value))
		}
		fieldsStr := strings.Join(fieldsLines, "\n")

		var urisStr, username, password, totp string
		if c.Type == vault.TypeLogin && c.Login != nil {
			username = c.Login.Username
			password = c.Login.Password
			totp = c.Login.TOTP
			if len(c.Login.URIs) > 0 {
				us := make([]string, 0, len(c.Login.URIs))
				for _, u := range c.Login.URIs {
					if u.URI != "" {
						us = append(us, u.URI)
					}
				}
				urisStr = strings.Join(us, ",")
			}
		}

		row := []string{
			folder,
			fav,
			typStr,
			c.Name,
			c.Notes,
			fieldsStr,
			reprompt,
			urisStr,
			username,
			password,
			totp,
		}
		if err := w.Write(row); err != nil {
			return nil, ExportStats{}, err
		}
		stats.ExportedCiphers++
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, ExportStats{}, err
	}
	stats.Folders = len(usedFolders)
	return buf.Bytes(), stats, nil
}

func parseBitwardenCSV(data []byte) (*ImportBundle, error) {
	clean := stripUTF8BOM(data)
	r := csv.NewReader(bytes.NewReader(clean))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	header, err := r.Read()
	if err != nil {
		return nil, ErrUnsupportedFormat
	}
	idx := headerIndexMap(header)
	if _, ok := idx["name"]; !ok {
		if _, ok2 := idx["login_username"]; !ok2 {
			return nil, ErrUnsupportedFormat
		}
	}

	bundle := &ImportBundle{Format: FormatBitwardenCSV}
	seenFolders := map[string]bool{}

	for rowNum := 2; ; rowNum++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:     rowNum,
				Message: fmt.Sprintf("Skipped malformed CSV row: %v", err),
			})
			continue
		}
		if isEmptyCSVRecord(rec) {
			continue
		}

		rawType := strings.ToLower(strings.TrimSpace(csvCell(rec, idx, "type")))
		var ct vault.CipherType
		switch rawType {
		case "", "login":
			ct = vault.TypeLogin
		case "note", "securenote", "secure note":
			ct = vault.TypeNote
		default:
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      rowNum,
				ItemName: strings.TrimSpace(csvCell(rec, idx, "name")),
				Message:  fmt.Sprintf("Unsupported CSV item type %q converted to secure note", rawType),
			})
			ct = vault.TypeNote
		}

		name := strings.TrimSpace(csvCell(rec, idx, "name"))
		notes := csvCell(rec, idx, "notes")
		folderPath := normalizeFolderPath(csvCell(rec, idx, "folder"))
		if folderPath != "" && !seenFolders[folderPath] {
			seenFolders[folderPath] = true
			bundle.Folders = append(bundle.Folders, folderPath)
		}

		favRaw := strings.ToLower(strings.TrimSpace(csvCell(rec, idx, "favorite")))
		fav := favRaw == "1" || favRaw == "true" || favRaw == "yes"
		reprompt, _ := strconv.Atoi(strings.TrimSpace(csvCell(rec, idx, "reprompt")))

		c := vault.Cipher{
			Type:     ct,
			Name:     name,
			Notes:    notes,
			Favorite: fav,
			Reprompt: reprompt,
			Fields:   parseBWCSVFields(csvCell(rec, idx, "fields")),
		}

		var firstURI, firstUser string
		if ct == vault.TypeLogin {
			l := &vault.Login{
				Username: csvCell(rec, idx, "login_username"),
				Password: csvCell(rec, idx, "login_password"),
				TOTP:     strings.TrimSpace(csvCell(rec, idx, "login_totp")),
			}
			firstUser = l.Username
			for _, u := range splitCSVURIs(csvCell(rec, idx, "login_uri")) {
				if firstURI == "" {
					firstURI = u
				}
				l.URIs = append(l.URIs, vault.LoginURI{URI: u})
			}
			c.Login = l
		}
		c.Name = fallbackItemName(c.Name, firstURI, firstUser)
		bundle.Items = append(bundle.Items, ImportItem{
			Cipher:     c,
			FolderPath: folderPath,
		})
	}

	if len(bundle.Items) == 0 {
		return nil, ErrEmptyImport
	}
	return bundle, nil
}

func parseBWCSVFields(raw string) []vault.Field {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var fields []vault.Field
	for line := range strings.SplitSeq(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if colon := strings.Index(line, ":"); colon >= 0 {
			name := strings.TrimSpace(line[:colon])
			val := strings.TrimSpace(line[colon+1:])
			if name != "" || val != "" {
				fields = append(fields, vault.Field{
					Name:  name,
					Value: val,
					Type:  vault.FieldText,
				})
			}
		} else {
			fields = append(fields, vault.Field{
				Name:  line,
				Value: "",
				Type:  vault.FieldText,
			})
		}
	}
	return fields
}

func splitCSVURIs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	var out []string
	for line := range strings.SplitSeq(normalized, "\n") {
		for part := range strings.SplitSeq(line, ",") {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func isEmptyCSVRecord(rec []string) bool {
	for _, cell := range rec {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
