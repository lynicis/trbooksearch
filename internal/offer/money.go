package offer

import (
	"errors"
	"math"
	"strings"
)

var errInvalidTRY = errors.New("invalid try amount")

// ParseTRY parses a nonnegative lira amount into kuruş without rounding.
// It accepts either decimal separator, but grouping requires an explicit fraction
// so an input such as 1.234 is not guessed to mean 1234 lira.
func ParseTRY(s string) (int64, error) {
	s = trimTRY(s)
	var cents int64
	var separator byte
	if decimal := strings.LastIndexAny(s, ".,"); decimal >= 0 {
		fraction := s[decimal+1:]
		if len(fraction) != 1 && len(fraction) != 2 {
			return 0, errInvalidTRY
		}
		for i := range len(fraction) {
			digit := fraction[i]
			if digit < '0' || digit > '9' {
				return 0, errInvalidTRY
			}
			cents = cents*10 + int64(digit-'0')
		}
		if len(fraction) == 1 {
			cents *= 10
		}
		separator = '.'
		if s[decimal] == '.' {
			separator = ','
		}
		s = s[:decimal]
	}

	limit := (math.MaxInt64 - cents) / 100
	var whole int64
	var width int
	var grouped bool
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digit := int64(c - '0')
			if whole > (limit-digit)/10 {
				return 0, errInvalidTRY
			}
			whole = whole*10 + digit
			width++
		case separator != 0 && c == separator:
			if width == 0 || width > 3 || (grouped && width != 3) {
				return 0, errInvalidTRY
			}
			grouped = true
			width = 0
		default:
			return 0, errInvalidTRY
		}
	}
	if width == 0 || (grouped && width != 3) {
		return 0, errInvalidTRY
	}
	return whole*100 + cents, nil
}

func trimTRY(s string) string {
	s = strings.TrimSpace(s)
	for _, currency := range [...]string{"TL", "TRY", "₺"} {
		if amount, ok := strings.CutPrefix(s, currency); ok {
			return strings.TrimSpace(amount)
		}
		if amount, ok := strings.CutSuffix(s, currency); ok {
			return strings.TrimSpace(amount)
		}
	}
	return s
}
