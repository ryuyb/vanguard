package portability

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"vanguard/internal/vault"
)

func parseChromeCSV(data []byte) (*ImportBundle, error) {
	return parseSimpleLoginCSV(data, FormatChromeCSV, loginCSVColumns{
		name:     []string{"name", "title"},
		url:      []string{"url", "website"},
		username: []string{"username", "user"},
		password: []string{"password"},
		notes:    []string{"note", "notes"},
	})
}

func parseFirefoxCSV(data []byte) (*ImportBundle, error) {
	return parseSimpleLoginCSV(data, FormatFirefoxCSV, loginCSVColumns{
		name:     []string{"name", "title"},
		url:      []string{"url", "formactionorigin"},
		username: []string{"username"},
		password: []string{"password"},
		notes:    []string{"notes", "note"},
	})
}

func parseAppleCSV(data []byte) (*ImportBundle, error) {
	return parseSimpleLoginCSV(data, FormatAppleCSV, loginCSVColumns{
		name:     []string{"title", "name"},
		url:      []string{"url", "website"},
		username: []string{"username"},
		password: []string{"password"},
		notes:    []string{"notes", "note"},
		totp:     []string{"otpauth", "totp"},
	})
}

type loginCSVColumns struct {
	name     []string
	url      []string
	username []string
	password []string
	notes    []string
	totp     []string
}

func parseSimpleLoginCSV(data []byte, format Format, cols loginCSVColumns) (*ImportBundle, error) {
	clean := stripUTF8BOM(data)
	r := csv.NewReader(bytes.NewReader(clean))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	header, err := r.Read()
	if err != nil {
		return nil, ErrUnsupportedFormat
	}
	idx := headerIndexMap(header)

	hasRequired := false
	for _, k := range cols.url {
		if _, ok := idx[k]; ok {
			hasRequired = true
			break
		}
	}
	if !hasRequired {
		for _, k := range cols.password {
			if _, ok := idx[k]; ok {
				hasRequired = true
				break
			}
		}
	}
	if !hasRequired {
		return nil, ErrUnsupportedFormat
	}

	bundle := &ImportBundle{Format: format}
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

		rawName := strings.TrimSpace(csvCell(rec, idx, cols.name...))
		rawURL := strings.TrimSpace(csvCell(rec, idx, cols.url...))
		username := csvCell(rec, idx, cols.username...)
		password := csvCell(rec, idx, cols.password...)
		notes := csvCell(rec, idx, cols.notes...)
		totp := ""
		if len(cols.totp) > 0 {
			totp = strings.TrimSpace(csvCell(rec, idx, cols.totp...))
		}

		// Skip Firefox internal sync entries if present.
		if format == FormatFirefoxCSV && strings.HasPrefix(strings.ToLower(rawURL), "chrome://") {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      rowNum,
				ItemName: rawURL,
				Message:  "Skipped browser-internal credential entry",
			})
			continue
		}

		l := &vault.Login{
			Username: username,
			Password: password,
			TOTP:     totp,
		}
		var firstURI string
		for _, u := range splitCSVURIs(rawURL) {
			if firstURI == "" {
				firstURI = u
			}
			l.URIs = append(l.URIs, vault.LoginURI{URI: u})
		}

		c := vault.Cipher{
			Type:  vault.TypeLogin,
			Name:  fallbackItemName(rawName, firstURI, username),
			Notes: notes,
			Login: l,
		}
		bundle.Items = append(bundle.Items, ImportItem{Cipher: c})
	}

	if len(bundle.Items) == 0 {
		return nil, ErrEmptyImport
	}
	return bundle, nil
}
