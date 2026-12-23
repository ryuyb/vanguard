package crypto

import (
	"errors"
	"strings"
	"testing"
)

func defaultRandomConfig(length int) GeneratorConfig {
	return GeneratorConfig{
		Algorithm:      GeneratorAlgorithmRandom,
		Length:         length,
		Lower:          true,
		Upper:          true,
		Digits:         true,
		Symbols:        true,
		AvoidAmbiguous: true,
	}
}

func TestGenerateRandomPasswordConstraints(t *testing.T) {
	cfg := defaultRandomConfig(20)
	for range 50 {
		got, err := GeneratePassword(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Value) != 20 {
			t.Fatalf("length = %d, want 20 (%q)", len(got.Value), got.Value)
		}
		for _, r := range got.Value {
			if strings.ContainsRune("0O1lI", r) {
				t.Fatalf("ambiguous character %q in %q", r, got.Value)
			}
		}
		if !strings.ContainsAny(got.Value, generatorLowerSafe) ||
			!strings.ContainsAny(got.Value, generatorUpperSafe) ||
			!strings.ContainsAny(got.Value, generatorDigitSafe) ||
			!strings.ContainsAny(got.Value, generatorSymSafe) {
			t.Fatalf("missing required class in %q", got.Value)
		}
		if got.Bits <= 0 || got.Bits != got.Bits { // NaN check
			t.Fatalf("bits = %v", got.Bits)
		}
		if got.Config.AvoidAmbiguous != true || got.Config.Length != 20 {
			t.Fatalf("normalized config = %+v", got.Config)
		}
	}
}

func TestGenerateRandomPasswordClampsAndErrors(t *testing.T) {
	got, err := GeneratePassword(GeneratorConfig{Algorithm: GeneratorAlgorithmRandom, Length: 2, Lower: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Value) != GeneratorMinLength {
		t.Fatalf("clamped length = %d, want %d", len(got.Value), GeneratorMinLength)
	}
	if _, err := GeneratePassword(GeneratorConfig{Algorithm: GeneratorAlgorithmRandom, Length: 20}); !errors.Is(err, ErrGeneratorNoCharset) {
		t.Fatalf("no charset error = %v", err)
	}
	if _, err := GeneratePassword(GeneratorConfig{Algorithm: "bogus"}); !errors.Is(err, ErrGeneratorUnknownAlgorithm) {
		t.Fatalf("unknown algorithm error = %v", err)
	}
}

func TestGenerateRandomPasswordFullSetsAllowAmbiguous(t *testing.T) {
	cfg := defaultRandomConfig(64)
	cfg.AvoidAmbiguous = false
	got, err := GeneratePassword(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Value) != 64 {
		t.Fatalf("length = %d", len(got.Value))
	}
	if got.Config.Length != 64 || got.Config.AvoidAmbiguous {
		t.Fatalf("normalized config = %+v", got.Config)
	}
}

func TestGeneratePassphrase(t *testing.T) {
	words, err := generatorWords()
	if err != nil {
		t.Fatal(err)
	}
	if len(words) != GeneratorWordListSize {
		t.Fatalf("word list = %d, want %d", len(words), GeneratorWordListSize)
	}
	cfg := GeneratorConfig{
		Algorithm:  GeneratorAlgorithmPassphrase,
		Words:      6,
		Separator:  "-",
		Capitalize: true,
		Number:     true,
	}
	got, err := GeneratePassword(cfg)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(got.Value, "-")
	if len(parts) != 6 {
		t.Fatalf("passphrase words = %d, want 6: %q", len(parts), got.Value)
	}
	hasDigit := false
	for i, p := range parts {
		if p == "" {
			t.Fatalf("empty word in %q", got.Value)
		}
		first := p[:1]
		if first != strings.ToUpper(first) {
			t.Fatalf("word %d not capitalized: %q", i, p)
		}
		if p[len(p)-1] >= '0' && p[len(p)-1] <= '9' {
			hasDigit = true
		}
	}
	if !hasDigit {
		t.Fatalf("expected appended digit in %q", got.Value)
	}
	wantBits := 6*12.925 + 3.321928
	if diff := got.Bits - wantBits; diff > 0.01 || diff < -0.01 {
		t.Fatalf("bits = %v, want ~%v", got.Bits, wantBits)
	}
	if got.Config.Algorithm != GeneratorAlgorithmPassphrase || got.Config.Words != 6 {
		t.Fatalf("config = %+v", got.Config)
	}
}

func TestGeneratePassphraseClampsAndSeparator(t *testing.T) {
	got, err := GeneratePassword(GeneratorConfig{Algorithm: GeneratorAlgorithmPassphrase, Words: 99, Separator: "?"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Config.Words != GeneratorMaxWords || got.Config.Separator != "-" {
		t.Fatalf("normalized config = %+v", got.Config)
	}
	if n := len(strings.Split(got.Value, "-")); n != GeneratorMaxWords {
		t.Fatalf("words = %d, want %d", n, GeneratorMaxWords)
	}
}

func TestGeneratorStrengthScore(t *testing.T) {
	cases := []struct {
		bits float64
		want int
	}{
		{20, 0},
		{45, 1},
		{65, 2},
		{85, 3},
		{121, 4},
	}
	for _, tc := range cases {
		if got := GeneratorStrengthScore(tc.bits); got != tc.want {
			t.Errorf("score(%v) = %d, want %d", tc.bits, got, tc.want)
		}
	}
}
