package offer

import (
	"errors"
	"unicode"
)

var errInvalidISBN = errors.New("invalid isbn")

// NormalizeISBN validates a declared ISBN-10 or ISBN-13 and returns canonical
// ISBN-13. Spaces and hyphens are ignored. A checksum alone does not make a SKU an ISBN.
func NormalizeISBN(s string) (string, error) {
	var digits [13]byte
	var n int
	for _, r := range s {
		if r == '-' || unicode.IsSpace(r) {
			continue
		}
		if n == len(digits) {
			return "", errInvalidISBN
		}
		switch {
		case r >= '0' && r <= '9':
			digits[n] = byte(r)
		case n == 9 && (r == 'X' || r == 'x'):
			digits[n] = 'X'
		default:
			return "", errInvalidISBN
		}
		n++
	}

	switch n {
	case 10:
		var sum int
		for i, digit := range digits[:9] {
			sum += (10 - i) * int(digit-'0')
		}
		check := 10
		if digits[9] != 'X' {
			check = int(digits[9] - '0')
		}
		if (sum+check)%11 != 0 {
			return "", errInvalidISBN
		}
		copy(digits[3:12], digits[:9])
		copy(digits[:3], "978")
		digits[12] = isbn13CheckDigit(digits[:12])
	case 13:
		// The 979-0 block is reserved for International Standard Music Numbers.
		bookPrefix := string(digits[:3]) == "978" || (string(digits[:3]) == "979" && digits[3] != '0')
		if !bookPrefix || digits[9] == 'X' || digits[12] != isbn13CheckDigit(digits[:12]) {
			return "", errInvalidISBN
		}
	default:
		return "", errInvalidISBN
	}
	return string(digits[:]), nil
}

func isbn13CheckDigit(base []byte) byte {
	var sum int
	for i, digit := range base {
		weight := 1
		if i%2 != 0 {
			weight = 3
		}
		sum += int(digit-'0') * weight
	}
	return '0' + byte((10-sum%10)%10)
}
