package security

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// commonPasswords are very common passwords, compared lowercased. They score 0.
var commonPasswords = map[string]bool{
	"123456": true, "password": true, "123456789": true, "12345678": true,
	"12345": true, "qwerty": true, "abc123": true, "football": true,
	"1234567": true, "monkey": true, "111111": true, "letmein": true,
	"1234": true, "1234567890": true, "dragon": true, "baseball": true,
	"sunshine": true, "iloveyou": true, "trustno1": true, "princess": true,
	"password1": true, "password123": true, "welcome": true, "admin": true,
	"admin123": true, "login": true, "passw0rd": true, "p@ssw0rd": true,
	"qwerty123": true, "qwertyuiop": true, "1q2w3e4r": true, "qazwsx": true,
	"zaq12wsx": true, "asdfgh": true, "zxcvbn": true, "zxcvbnm": true,
	"shadow": true, "superman": true, "batman": true, "master": true,
	"michael": true, "jennifer": true, "jordan": true, "hello": true,
	"hello123": true, "freedom": true, "whatever": true, "starwars": true,
	"universal": true, "solo": true, "access": true, "secret": true,
	"changeme": true, "hunter": true, "hunter2": true, "000000": true,
	"666666": true, "888888": true, "654321": true, "11111111": true,
	"00000000": true, "123123": true, "1qaz2wsx": true, "qwe123": true,
}

// commonWords are substrings that make an otherwise long password weak.
var commonWords = []string{
	"password", "qwerty", "admin", "welcome", "letmein", "iloveyou",
	"monkey", "dragon", "football", "baseball", "sunshine", "princess",
	"trustno1", "shadow", "superman", "batman", "master", "login",
	"abcdef", "123456", "000000", "111111", "qazwsx", "1q2w3e",
	"asdfgh", "zxcvbn", "passw0rd", "p@ssw0rd", "secret", "changeme",
	"hunter", "qwertyuiop",
}

// keyboardRows are consecutive keyboard runs that count as guesses rather than
// randomness.
var keyboardRows = []string{
	"qwertyuiop", "asdfghjkl", "zxcvbnm", "1234567890", "qazwsx", "wsxedc",
}

// ScorePassword estimates how hard a password is to guess on the 0–4
// zxcvbn-style scale: 0 is trivially guessable, 4 is strong. It is a local
// heuristic over length, character variety, repeated characters, sequences,
// keyboard runs, common words and years; it never leaves this process.
func ScorePassword(pw string) int {
	if pw == "" {
		return 0
	}
	runes := []rune(pw)
	n := len(runes)
	lower := strings.ToLower(pw)

	if commonPasswords[lower] {
		return 0
	}
	// A common password with a trivial tail ("password1!", "password2024")
	// is only marginally better than the bare word.
	if base, ok := stripTrivialSuffix(lower); ok && base != "" && commonPasswords[base] {
		return 1
	}

	pool := 0
	var hasLower, hasUpper, hasDigit, hasSymbol, hasOther bool
	for _, r := range runes {
		switch {
		case r >= 'a' && r <= 'z':
			hasLower = true
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= '0' && r <= '9':
			hasDigit = true
		case unicode.IsLetter(r):
			hasOther = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	if hasLower {
		pool += 26
	}
	if hasUpper {
		pool += 26
	}
	if hasDigit {
		pool += 10
	}
	if hasSymbol {
		pool += 33
	}
	if hasOther {
		pool += 50
	}
	if pool == 0 {
		pool = 26
	}
	if n < 4 {
		return 0
	}
	if allSameRune(runes) {
		return 0
	}

	bits := float64(n) * math.Log2(float64(pool))
	if n < 6 {
		bits -= 12
	}

	// Repeated characters ("aaaa", "1111").
	run := 1
	for i := 1; i < n; i++ {
		if runes[i] == runes[i-1] {
			run++
			continue
		}
		if run >= 3 {
			bits -= float64(run-2) * 5
		}
		run = 1
	}
	if run >= 3 {
		bits -= float64(run-2) * 5
	}

	// Ascending or descending runs ("abc", "123", "cba").
	seq := 1
	dir := 0
	for i := 1; i < n; i++ {
		diff := runes[i] - runes[i-1]
		if diff == 1 || diff == -1 {
			if dir == 0 || dir == int(diff) {
				dir = int(diff)
				seq++
				continue
			}
		}
		if seq >= 3 {
			bits -= float64(seq-2) * 5
		}
		seq, dir = 1, 0
	}
	if seq >= 3 {
		bits -= float64(seq-2) * 5
	}

	// Keyboard rows and their reverses.
	keyPenalty := 0.0
	for _, row := range keyboardRows {
		for _, candidate := range []string{row, reverseString(row)} {
			if l := longestCommonSubstring(lower, candidate); l >= 4 {
				keyPenalty += float64(l-2) * 4
			}
		}
	}
	if keyPenalty > 32 {
		keyPenalty = 32
	}
	bits -= keyPenalty

	// Common words anywhere in the password.
	wordPenalty := 0.0
	for _, w := range commonWords {
		if strings.Contains(lower, w) {
			wordPenalty += float64(len(w)) * 3
		}
	}
	if wordPenalty > bits*0.6 {
		wordPenalty = bits * 0.6
	}
	bits -= wordPenalty

	// Years and four-digit date fragments (1900–2099).
	years := 0
	for i := 0; i+4 <= n; i++ {
		allDigits := true
		for j := range 4 {
			if runes[i+j] < '0' || runes[i+j] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			continue
		}
		v := 0
		for j := range 4 {
			v = v*10 + int(runes[i+j]-'0')
		}
		if v >= 1900 && v <= 2099 {
			years++
		}
	}
	if years > 2 {
		years = 2
	}
	bits -= float64(years) * 10

	if bits < 0 {
		bits = 0
	}
	score := scoreForBits(bits)
	// Dictionary words stitched together with a short tail ("password123password")
	// stay guessable however long they look: cap the score by what is left after
	// taking the common words out.
	if rest, matched := stripCommonWords(lower); matched {
		switch {
		case rest == 0 && score > 1:
			score = 1
		case rest <= 4 && score > 2:
			score = 2
		}
	}
	return score
}

func scoreForBits(bits float64) int {
	switch {
	case bits < 20:
		return 0
	case bits < 35:
		return 1
	case bits < 50:
		return 2
	case bits < 66:
		return 3
	default:
		return 4
	}
}

// stripCommonWords removes every common dictionary word from the lowercased
// password and returns how many runes are left, so a chain of words
// cannot add up to a high score. It also reports whether any word matched.
func stripCommonWords(lower string) (rest int, matched bool) {
	runes := []rune(lower)
	out := make([]rune, 0, len(runes))
	for i := 0; i < len(runes); {
		found := 0
		for _, w := range commonWords {
			wr := []rune(w)
			if len(wr) < 4 || i+len(wr) > len(runes) {
				continue
			}
			if string(runes[i:i+len(wr)]) == w && len(wr) > found {
				found = len(wr)
			}
		}
		if found > 0 {
			matched = true
			i += found
			continue
		}
		out = append(out, runes[i])
		i++
	}
	return len(out), matched
}

func allSameRune(runes []rune) bool {
	for i := 1; i < len(runes); i++ {
		if runes[i] != runes[0] {
			return false
		}
	}
	return true
}

// stripTrivialSuffix removes up to four trailing digits or common symbols so
// "password!" and "password1234" can be checked against the common list.
func stripTrivialSuffix(s string) (string, bool) {
	const trivial = "0123456789!@#$%^&*._-"
	end := len(s)
	removed := 0
	for end > 0 && removed < 4 {
		r, size := utf8.DecodeLastRuneInString(s[:end])
		if !strings.ContainsRune(trivial, r) {
			break
		}
		end -= size
		removed++
	}
	if removed == 0 {
		return s, false
	}
	return s[:end], end > 0
}

func reverseString(s string) string {
	runes := []rune(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

func longestCommonSubstring(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	prev := make([]int, len(rb)+1)
	best := 0
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		for j := 1; j <= len(rb); j++ {
			if ra[i-1] == rb[j-1] {
				cur[j] = prev[j-1] + 1
				if cur[j] > best {
					best = cur[j]
				}
			}
		}
		prev = cur
	}
	return best
}
