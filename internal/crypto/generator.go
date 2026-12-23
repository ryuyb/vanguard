package crypto

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The password generator's shared configuration and output. Both the
// standalone generator page and the Create Login / Send forms use this core so
// there is one source of randomness, constraint checking, and entropy math.
const (
	GeneratorAlgorithmRandom     = "random"
	GeneratorAlgorithmPassphrase = "passphrase"

	GeneratorMinLength = 8
	GeneratorMaxLength = 64
	GeneratorMinWords  = 4
	GeneratorMaxWords  = 8

	GeneratorDefaultWords = 6

	// GeneratorWordListSize is the number of words in the embedded EFF large
	// word list (7776 = 6^5, about 12.9 bits per word).
	GeneratorWordListSize = 7776
)

// GeneratorConfig describes how a password should be generated. Length and
// character classes apply to the random algorithm; words, separator,
// capitalization, and the trailing digit apply to the passphrase algorithm.
type GeneratorConfig struct {
	Algorithm      string `json:"algorithm"`
	Length         int    `json:"length,omitempty"`
	Lower          bool   `json:"lower,omitempty"`
	Upper          bool   `json:"upper,omitempty"`
	Digits         bool   `json:"digits,omitempty"`
	Symbols        bool   `json:"symbols,omitempty"`
	AvoidAmbiguous bool   `json:"avoidAmbiguous,omitempty"`
	Words          int    `json:"words,omitempty"`
	Separator      string `json:"separator,omitempty"`
	Capitalize     bool   `json:"capitalize,omitempty"`
	Number         bool   `json:"number,omitempty"`
}

// GeneratedPassword is the result of GeneratePassword: the secret value, the
// algorithm that produced it, its estimated entropy in bits, and the
// normalized configuration used.
type GeneratedPassword struct {
	Value     string
	Algorithm string
	Bits      float64
	Config    GeneratorConfig
}

// Generator errors never carry generated secret material.
var (
	ErrGeneratorNoCharset          = errors.New("at least one character set is required")
	ErrGeneratorUnknownAlgorithm   = errors.New("unknown generation algorithm")
	ErrGeneratorRandomSourceFailed = errors.New("random source failed")
)

var (
	generatorWordListOnce sync.Once
	generatorWordList     []string
	generatorWordListErr  error
)

//go:embed eff_wordlist.txt
var effWordListData string

// generatorWords returns the EFF large word list (7776 English words),
// embedded so passphrase generation works offline.
func generatorWords() ([]string, error) {
	generatorWordListOnce.Do(func() {
		lines := strings.Split(strings.ReplaceAll(effWordListData, "\r\n", "\n"), "\n")
		words := make([]string, 0, GeneratorWordListSize)
		for _, line := range lines {
			w := strings.TrimSpace(line)
			if w == "" {
				continue
			}
			words = append(words, w)
		}
		if len(words) != GeneratorWordListSize {
			generatorWordListErr = fmt.Errorf("embedded word list has %d words, want %d", len(words), GeneratorWordListSize)
			return
		}
		generatorWordList = words
	})
	return generatorWordList, generatorWordListErr
}

// Character sets. The "safe" sets exclude the visually ambiguous characters
// 0/O/1/l/I.
const (
	generatorLowerFull = "abcdefghijklmnopqrstuvwxyz"
	generatorLowerSafe = "abcdefghijkmnopqrstuvwxyz"
	generatorUpperFull = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	generatorUpperSafe = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	generatorDigitFull = "0123456789"
	generatorDigitSafe = "23456789"
	generatorSymFull   = "!@#$%&*-_"
	generatorSymSafe   = "!@#$%&*-_"
)

func generatorClassSets(cfg GeneratorConfig) []string {
	var sets []string
	if cfg.Lower {
		if cfg.AvoidAmbiguous {
			sets = append(sets, generatorLowerSafe)
		} else {
			sets = append(sets, generatorLowerFull)
		}
	}
	if cfg.Upper {
		if cfg.AvoidAmbiguous {
			sets = append(sets, generatorUpperSafe)
		} else {
			sets = append(sets, generatorUpperFull)
		}
	}
	if cfg.Digits {
		if cfg.AvoidAmbiguous {
			sets = append(sets, generatorDigitSafe)
		} else {
			sets = append(sets, generatorDigitFull)
		}
	}
	if cfg.Symbols {
		if cfg.AvoidAmbiguous {
			sets = append(sets, generatorSymSafe)
		} else {
			sets = append(sets, generatorSymFull)
		}
	}
	return sets
}

// generatorRandInt returns a uniform random integer in [0, max) from
// crypto/rand. A failure is returned, never replaced with a weaker fallback.
func generatorRandInt(max int) (int, error) {
	if max <= 0 {
		return 0, fmt.Errorf("generator: invalid bound %d", max)
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrGeneratorRandomSourceFailed, err)
	}
	return int(v.Int64()), nil
}

func generatorShuffle(buf []byte) error {
	for i := len(buf) - 1; i > 0; i-- {
		j, err := generatorRandInt(i + 1)
		if err != nil {
			return err
		}
		buf[i], buf[j] = buf[j], buf[i]
	}
	return nil
}

// GeneratePassword generates a password or memorable passphrase from cfg.
// Invalid lengths and word counts are clamped to the supported ranges; an
// empty character-set selection or a failed random source is an error.
func GeneratePassword(cfg GeneratorConfig) (GeneratedPassword, error) {
	algo := cfg.Algorithm
	if algo == "" {
		algo = GeneratorAlgorithmRandom
	}
	switch algo {
	case GeneratorAlgorithmRandom:
		return generateRandomPassword(cfg)
	case GeneratorAlgorithmPassphrase:
		return generatePassphrase(cfg)
	default:
		return GeneratedPassword{}, ErrGeneratorUnknownAlgorithm
	}
}

func generateRandomPassword(cfg GeneratorConfig) (GeneratedPassword, error) {
	length := clampGeneratorInt(cfg.Length, GeneratorMinLength, GeneratorMaxLength)
	sets := generatorClassSets(cfg)
	if len(sets) == 0 {
		return GeneratedPassword{}, ErrGeneratorNoCharset
	}
	pool := strings.Join(sets, "")
	if len(pool) == 0 {
		return GeneratedPassword{}, ErrGeneratorNoCharset
	}

	buf := make([]byte, length)
	// One character from every selected class, then the rest from the combined
	// pool, then an unbiased Fisher-Yates shuffle so positions stay random.
	for i := 0; i < len(sets) && i < length; i++ {
		idx, err := generatorRandInt(len(sets[i]))
		if err != nil {
			return GeneratedPassword{}, err
		}
		buf[i] = sets[i][idx]
	}
	for i := len(sets); i < length; i++ {
		idx, err := generatorRandInt(len(pool))
		if err != nil {
			return GeneratedPassword{}, err
		}
		buf[i] = pool[idx]
	}
	if err := generatorShuffle(buf); err != nil {
		return GeneratedPassword{}, err
	}

	normalized := GeneratorConfig{
		Algorithm:      GeneratorAlgorithmRandom,
		Length:         length,
		Lower:          cfg.Lower,
		Upper:          cfg.Upper,
		Digits:         cfg.Digits,
		Symbols:        cfg.Symbols,
		AvoidAmbiguous: cfg.AvoidAmbiguous,
	}
	return GeneratedPassword{
		Value:     string(buf),
		Algorithm: GeneratorAlgorithmRandom,
		Bits:      float64(length) * math.Log2(float64(len(pool))),
		Config:    normalized,
	}, nil
}

func generatePassphrase(cfg GeneratorConfig) (GeneratedPassword, error) {
	words, err := generatorWords()
	if err != nil {
		return GeneratedPassword{}, err
	}
	count := clampGeneratorInt(cfg.Words, GeneratorMinWords, GeneratorMaxWords)
	picked := make([]string, count)
	for i := range picked {
		idx, err := generatorRandInt(len(words))
		if err != nil {
			return GeneratedPassword{}, err
		}
		picked[i] = words[idx]
	}
	if cfg.Capitalize {
		for i, w := range picked {
			if w == "" {
				continue
			}
			r, size := utf8.DecodeRuneInString(w)
			picked[i] = string(unicode.ToUpper(r)) + w[size:]
		}
	}
	if cfg.Number {
		idx, err := generatorRandInt(count)
		if err != nil {
			return GeneratedPassword{}, err
		}
		digit, err := generatorRandInt(10)
		if err != nil {
			return GeneratedPassword{}, err
		}
		picked[idx] += fmt.Sprint(digit)
	}
	separator := cfg.Separator
	switch separator {
	case "-", ".", "_", " ":
	default:
		separator = "-"
	}
	bits := float64(count) * math.Log2(GeneratorWordListSize)
	if cfg.Number {
		bits += math.Log2(10)
	}
	normalized := GeneratorConfig{
		Algorithm:  GeneratorAlgorithmPassphrase,
		Words:      count,
		Separator:  separator,
		Capitalize: cfg.Capitalize,
		Number:     cfg.Number,
	}
	return GeneratedPassword{
		Value:     strings.Join(picked, separator),
		Algorithm: GeneratorAlgorithmPassphrase,
		Bits:      bits,
		Config:    normalized,
	}, nil
}

func clampGeneratorInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// GeneratorStrengthScore maps estimated entropy bits to the app's five-step
// strength scale (0 weak .. 4 fantastic), matching the UI thresholds.
func GeneratorStrengthScore(bits float64) int {
	switch {
	case bits >= 100:
		return 4
	case bits >= 80:
		return 3
	case bits >= 60:
		return 2
	case bits >= 40:
		return 1
	default:
		return 0
	}
}
