package vault

import "strings"

// CardBrands lists the official Bitwarden card brands in display order.
var CardBrands = []string{
	"Visa",
	"Mastercard",
	"Amex",
	"Discover",
	"Diners Club",
	"JCB",
	"Maestro",
	"UnionPay",
	"RuPay",
	"Other",
}

// DetectCardBrand infers the Bitwarden card brand from a card number's leading
// digits (ignoring spaces and hyphens). Returns "" when no known brand matches.
func DetectCardBrand(number string) string {
	var b strings.Builder
	b.Grow(len(number))
	for _, r := range number {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 0 {
		return ""
	}
	switch {
	case strings.HasPrefix(d, "4"):
		return "Visa"
	case strings.HasPrefix(d, "34") || strings.HasPrefix(d, "37"):
		return "Amex"
	case hasPrefixRange(d, 51, 55) || hasPrefixRange(d, 2221, 2720):
		return "Mastercard"
	case strings.HasPrefix(d, "62"):
		return "UnionPay"
	case hasPrefixRange(d, 3528, 3589):
		return "JCB"
	case strings.HasPrefix(d, "6521") || strings.HasPrefix(d, "6522") || strings.HasPrefix(d, "508") || hasPrefixRange(d, 6070, 6085):
		return "RuPay"
	case strings.HasPrefix(d, "6011") || strings.HasPrefix(d, "65") || hasPrefixRange(d, 644, 649):
		return "Discover"
	case strings.HasPrefix(d, "36") || strings.HasPrefix(d, "38") || strings.HasPrefix(d, "39") || hasPrefixRange(d, 300, 305):
		return "Diners Club"
	case strings.HasPrefix(d, "50") || hasPrefixRange(d, 56, 60) || hasPrefixRange(d, 63, 69):
		return "Maestro"
	}
	return ""
}

func hasPrefixRange(digits string, low, high int) bool {
	width := 0
	for n := high; n > 0; n /= 10 {
		width++
	}
	if len(digits) < width {
		return false
	}
	val := 0
	for i := 0; i < width; i++ {
		val = val*10 + int(digits[i]-'0')
	}
	return val >= low && val <= high
}
