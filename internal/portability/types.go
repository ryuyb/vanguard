// Package portability implements vault export and multi-format import codecs,
// format detection, duplicate detection, and folder merge planning.
package portability

import (
	"errors"
	"strings"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// MaxImportFileBytes bounds the size of an import file read into memory.
const MaxImportFileBytes = 50 << 20 // 50 MiB

// Format identifies a supported import or export file format.
type Format string

const (
	FormatAuto                   Format = "auto"
	FormatBitwardenEncryptedJSON Format = "bitwarden_encrypted_json"
	FormatBitwardenJSON          Format = "bitwarden_json"
	FormatBitwardenZIP           Format = "bitwarden_zip"
	FormatBitwardenCSV           Format = "bitwarden_csv"
	Format1Password1PUX          Format = "1password_1pux"
	Format1PasswordCSV           Format = "1password_csv"
	FormatAppleCSV               Format = "apple_csv"
	FormatChromeCSV              Format = "chrome_csv"
	FormatFirefoxCSV             Format = "firefox_csv"
)

// Sentinel errors returned by Parse / Detect / Export.
var (
	ErrPasswordRequired   = errors.New("password required to decrypt export file")
	ErrWrongPassword      = errors.New("incorrect export file password")
	ErrAccountKeyMismatch = errors.New("account-restricted export cannot be decrypted with the current account")
	ErrUnsupportedFormat  = errors.New("unsupported or unrecognized file format")
	ErrFileTooLarge       = errors.New("import file exceeds maximum supported size")
	ErrEmptyImport        = errors.New("import file contains no items")
)

// DefaultExportKDF is the Argon2id parameter set used for password-protected
// Bitwarden encrypted JSON exports (matching Bitwarden's recommended defaults).
var DefaultExportKDF = crypto.KDFParams{
	Type:        crypto.KDFArgon2id,
	Iterations:  3,
	Memory:      64, // MiB
	Parallelism: 4,
}

// ExportOptions configures an export operation.
type ExportOptions struct {
	Format          Format
	Password        string
	KDF             crypto.KDFParams
	IncludeTrash    bool
	FetchAttachment func(cipherID string, att vault.Attachment) ([]byte, error)
}

// ExportStats summarizes what an export wrote.
type ExportStats struct {
	TotalCiphers        int
	ExportedCiphers     int
	SkippedCiphers      int
	Folders             int
	ExportedAttachments int
}

// ParseOptions configures an import parse operation.
type ParseOptions struct {
	Format             Format
	Filename           string
	Password           string
	DecryptWithAccount func(enc string) (string, error)
}

// ImportAttachment carries a decrypted file extracted from a ZIP or .1pux import.
type ImportAttachment struct {
	FileName string
	Data     []byte
}

// ImportItem is a single parsed vault item before folder ID resolution.
type ImportItem struct {
	Cipher      vault.Cipher
	FolderPath  string
	Attachments []ImportAttachment
}

// ImportWarning describes a non-fatal conversion note or skipped record.
type ImportWarning struct {
	Row      int
	ItemName string
	Message  string
}

// ImportBundle is the decoded payload of an import file.
type ImportBundle struct {
	Format            Format
	Encrypted         bool
	PasswordProtected bool
	Folders           []string
	Items             []ImportItem
	Warnings          []ImportWarning
}

// TypeCounts counts items by vault.CipherType.
type TypeCounts struct {
	Login          int
	Note           int
	Card           int
	Identity       int
	SSHKey         int
	BankAccount    int
	DriversLicense int
	Passport       int
}

// Add increments the counter for t.
func (c *TypeCounts) Add(t vault.CipherType) {
	switch t {
	case vault.TypeLogin:
		c.Login++
	case vault.TypeNote:
		c.Note++
	case vault.TypeCard:
		c.Card++
	case vault.TypeIdentity:
		c.Identity++
	case vault.TypeSSHKey:
		c.SSHKey++
	case vault.TypeBankAccount:
		c.BankAccount++
	case vault.TypeDriversLicense:
		c.DriversLicense++
	case vault.TypePassport:
		c.Passport++
	}
}

// Total returns the sum of all type counters.
func (c TypeCounts) Total() int {
	return c.Login + c.Note + c.Card + c.Identity + c.SSHKey +
		c.BankAccount + c.DriversLicense + c.Passport
}

// ImportPlan captures the resolved folder merges and duplicate skips against a
// target vault before committing an import.
type ImportPlan struct {
	Bundle           *ImportBundle
	TargetFolder     string
	SkipDuplicates   bool
	DuplicateIndices map[int]bool
	DuplicateCount   int
	NewFolders       []string
	ReusedFolders    []string
	Counts           TypeCounts
	ToImportCount    int
	AttachmentCount  int
}

// Export serializes v in the format specified by opts.
func Export(v vault.Vault, opts ExportOptions) ([]byte, ExportStats, error) {
	switch opts.Format {
	case FormatBitwardenEncryptedJSON:
		return exportBitwardenEncryptedJSON(v, opts)
	case FormatBitwardenJSON:
		return exportBitwardenJSON(v, opts)
	case FormatBitwardenZIP:
		return exportBitwardenZIP(v, opts)
	case FormatBitwardenCSV:
		return exportBitwardenCSV(v, opts)
	default:
		return nil, ExportStats{}, ErrUnsupportedFormat
	}
}

// Parse inspects and decodes data into an ImportBundle.
func Parse(data []byte, opts ParseOptions) (*ImportBundle, error) {
	if len(data) > MaxImportFileBytes {
		return nil, ErrFileTooLarge
	}
	fmtKind := opts.Format
	if fmtKind == "" || fmtKind == FormatAuto {
		detected, err := Detect(opts.Filename, data)
		if err != nil {
			return nil, err
		}
		fmtKind = detected
	}

	switch fmtKind {
	case FormatBitwardenEncryptedJSON, FormatBitwardenJSON:
		return parseBitwardenJSON(data, opts)
	case FormatBitwardenZIP:
		return parseBitwardenZIP(data)
	case FormatBitwardenCSV:
		return parseBitwardenCSV(data)
	case Format1Password1PUX:
		return parse1PUX(data)
	case Format1PasswordCSV:
		return parse1PasswordCSV(data)
	case FormatAppleCSV:
		return parseAppleCSV(data)
	case FormatChromeCSV:
		return parseChromeCSV(data)
	case FormatFirefoxCSV:
		return parseFirefoxCSV(data)
	default:
		return nil, ErrUnsupportedFormat
	}
}

// stripUTF8BOM removes a leading UTF-8 BOM if present.
func stripUTF8BOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

// normalizeFolderPath cleans a folder path using vault.FolderPath.
func normalizeFolderPath(raw string) string {
	p, ok := vault.FolderPath(raw)
	if !ok {
		return ""
	}
	return p
}

// fallbackItemName produces a non-empty item title when the source omits one.
func fallbackItemName(name, uri, username string) string {
	if s := strings.TrimSpace(name); s != "" {
		return s
	}
	if u := strings.TrimSpace(uri); u != "" {
		u = strings.TrimPrefix(u, "https://")
		u = strings.TrimPrefix(u, "http://")
		if idx := strings.IndexAny(u, "/?#"); idx > 0 {
			u = u[:idx]
		}
		if u != "" {
			return u
		}
	}
	if u := strings.TrimSpace(username); u != "" {
		return u
	}
	return "Untitled"
}
