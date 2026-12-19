package vault

import (
	"time"
)

// Day is a date at noon, so that a time zone never moves it a Day.
func Day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 12, 0, 0, 0, time.Local)
}

// SeededVault is the vault a new install shows, so the window has something
// to be. Its folders, its items and their fields are the shapes the UI is
// built for: one of each type, a login with two websites, a passkey and a
// code, a card and an identity with the fields a person fills.
func SeededVault() Vault {
	exact, host := MatchExact, MatchHost
	return Vault{
		Folders: []Folder{
			{ID: "work", Name: "Work"},
			{ID: "personal", Name: "Personal"},
		},
		Ciphers: []Cipher{
			{
				ID: "1", Type: TypeLogin, Name: "GitHub", FolderID: "work", Favorite: true,
				CreatedAt: Day(2026, time.December, 2), UpdatedAt: Day(2026, time.December, 14),
				Login: &Login{
					Username:             "avery",
					Password:             "gh-token-3f9a2c7e1b5d8406",
					TOTP:                 "JBSWY3DPEHPK3PXP",
					PasswordRevisionDate: Day(2026, time.November, 30),
					URIs: []LoginURI{
						{URI: "https://github.com", Match: &exact},
						{URI: "https://gist.github.com", Match: &host},
					},
					Passkeys: []Passkey{
						{RpID: "github.com", UserName: "avery", CreatedAt: Day(2026, time.December, 2)},
					},
				},
				Fields: []Field{
					{Name: "Recovery email", Value: "me@example.com", Type: FieldText},
					{Name: "PIN", Value: "4018", Type: FieldHidden},
				},
				Notes: "Personal account. 2FA lives in the Authenticator app.",
			},
			{
				ID: "2", Type: TypeCard, Name: "Visa •••• 4021", FolderID: "personal", Favorite: true,
				CreatedAt: Day(2026, time.September, 12), UpdatedAt: Day(2026, time.December, 1),
				Card: &Card{
					CardholderName: "AVERY CHEN",
					Brand:          "Visa",
					Number:         "4021402140214021",
					ExpMonth:       "09",
					ExpYear:        "2028",
					Code:           "812",
				},
				Notes: "Billing address on file. Travel card.",
			},
			{
				ID: "3", Type: TypeIdentity, Name: "Avery Chen", FolderID: "work",
				CreatedAt: Day(2026, time.August, 3), UpdatedAt: Day(2026, time.November, 20),
				Identity: &Identity{
					Title:      "Mr.",
					FirstName:  "Avery",
					LastName:   "Chen",
					Address1:   "88 Zhongguancun St, Apt 402",
					City:       "Haidian",
					State:      "Beijing",
					PostalCode: "100080",
					Country:    "China",
					Company:    "Alma Labs",
					Email:      "avery@example.com",
					Phone:      "+86 138 0000 0000",
					Username:   "avery",
					SSN:        "123-45-6789",
				},
			},
			{
				ID: "4", Type: TypeLogin, Name: "Cloudflare", FolderID: "work",
				CreatedAt: Day(2026, time.July, 18), UpdatedAt: Day(2026, time.October, 3),
				Login: &Login{
					Username: "avery",
					Password: "cf-9d21be7c40a3",
					URIs:     []LoginURI{{URI: "https://dash.cloudflare.com"}},
				},
			},
			{
				ID: "5", Type: TypeLogin, Name: "Alma", FolderID: "personal", Favorite: false,
				CreatedAt: Day(2026, time.June, 1), UpdatedAt: Day(2026, time.December, 10),
				Login: &Login{
					Username: "avery@example.com",
					Password: "correct-horse-battery",
					URIs:     []LoginURI{{URI: "https://alma.app"}},
				},
			},
			{
				ID: "6", Type: TypeSSHKey, Name: "Work SSH key", FolderID: "work",
				CreatedAt: Day(2026, time.November, 5), UpdatedAt: Day(2026, time.November, 5),
				SSHKey: &SSHKey{
					PrivateKey:     "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----",
					PublicKey:      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIH8x2Qk7mZ0pLr4vN1sT6yB3cU9aF5gH",
					KeyFingerprint: "SHA256:9fK2mQ1xVb7Lp0RtYc3nWz8dEa5hJg4sU1oX",
				},
			},
			{
				ID: "7", Type: TypeNote, Name: "Recovery codes", FolderID: "personal",
				CreatedAt: Day(2026, time.October, 1), UpdatedAt: Day(2026, time.October, 1),
				Notes: "2f9a-11bc-7d3e\n4c81-9a02-ee5f\nb7d4-3a19-cc80\ne0f2-8b47-1d6a",
			},
			{
				ID: "8", Type: TypeLogin, Name: "Linear", FolderID: "work",
				CreatedAt: Day(2026, time.March, 22), UpdatedAt: Day(2026, time.September, 8),
				Login: &Login{
					Username: "avery",
					Password: "lin-4c81a02e",
					URIs:     []LoginURI{{URI: "https://linear.app", Match: &host}},
				},
			},
		},
	}
}
