package vault

import "reflect"

// AllCipherTypes returns the supported Bitwarden cipher types in UI display order.
func AllCipherTypes() []CipherType {
	return []CipherType{
		TypeLogin,
		TypeCard,
		TypeNote,
		TypeIdentity,
		TypeSSHKey,
		TypeBankAccount,
		TypeDriversLicense,
		TypePassport,
	}
}

// SameCipher reports whether two ciphers hold identical contents.
func SameCipher(x, y Cipher) bool {
	return reflect.DeepEqual(x, y)
}

// SameCiphers reports whether two cipher slices hold identical items in order.
func SameCiphers(x, y []Cipher) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if !SameCipher(x[i], y[i]) {
			return false
		}
	}
	return true
}

// SameSend reports whether two Sends hold identical contents.
func SameSend(x, y Send) bool {
	return reflect.DeepEqual(x, y)
}

// SameSends reports whether two Send slices hold identical items in order.
func SameSends(x, y []Send) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if !SameSend(x[i], y[i]) {
			return false
		}
	}
	return true
}

// SameVault reports whether two vaults hold identical folders, organizations,
// collections, ciphers, Sends, and security metadata.
func SameVault(x, y Vault) bool {
	if len(x.Folders) != len(y.Folders) ||
		len(x.Organizations) != len(y.Organizations) ||
		len(x.Collections) != len(y.Collections) ||
		len(x.Ciphers) != len(y.Ciphers) ||
		len(x.Sends) != len(y.Sends) {
		return false
	}
	for i := range x.Folders {
		if x.Folders[i] != y.Folders[i] {
			return false
		}
	}
	for i := range x.Organizations {
		if x.Organizations[i] != y.Organizations[i] {
			return false
		}
	}
	for i := range x.Collections {
		if x.Collections[i] != y.Collections[i] {
			return false
		}
	}
	if !SameCiphers(x.Ciphers, y.Ciphers) || !SameSends(x.Sends, y.Sends) {
		return false
	}
	return reflect.DeepEqual(x.Security, y.Security)
}
