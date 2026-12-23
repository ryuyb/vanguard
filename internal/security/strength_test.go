package security

import "testing"

func TestScorePassword(t *testing.T) {
	cases := []struct {
		name string
		pw   string
		want func(int) bool
	}{
		{"empty", "", func(s int) bool { return s == 0 }},
		{"common digits", "123456", func(s int) bool { return s == 0 }},
		{"common word", "password", func(s int) bool { return s == 0 }},
		{"common with tail", "password123password", func(s int) bool { return s <= 2 }},
		{"common with year", "password2024", func(s int) bool { return s <= 1 }},
		{"short password", "password123", func(s int) bool { return s <= 2 }},
		{"repeated", "aaaaaaaa", func(s int) bool { return s == 0 }},
		{"sequence", "abc123", func(s int) bool { return s <= 1 }},
		{"keyboard run", "qwertyuiop", func(s int) bool { return s <= 2 }},
		{"long passphrase", "correct-horse-battery", func(s int) bool { return s >= 3 }},
		{"random strong", "9x!Kp2#mLq7@Vz", func(s int) bool { return s == 4 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ScorePassword(tc.pw)
			if got < 0 || got > 4 {
				t.Fatalf("score out of range: %d", got)
			}
			if !tc.want(got) {
				t.Fatalf("ScorePassword(%q) = %d", tc.pw, got)
			}
		})
	}
}

func TestScorePasswordDeterministic(t *testing.T) {
	for _, pw := range []string{"password", "correct-horse-battery", "aB3$xY9!zQ"} {
		first := ScorePassword(pw)
		for range 5 {
			if got := ScorePassword(pw); got != first {
				t.Fatalf("score for %q changed: %d then %d", pw, first, got)
			}
		}
	}
}
