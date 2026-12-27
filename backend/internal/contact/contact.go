// Package contact brings phone numbers and email addresses into one form, so
// that user records sharing an address are recognized by comparing text.
package contact

import (
	"fmt"
	"regexp"
	"strings"
)

// Channel is a way to reach a user.
type Channel string

const (
	SMS   Channel = "sms"
	Email Channel = "email"
)

var (
	phoneSeparators = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "")
	phonePattern    = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

	// ASCII only: lowercasing letters such as "İ" would change the address.
	emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
)

// Normalize returns the form of address that is stored and compared.
func Normalize(channel Channel, address string) (string, error) {
	switch channel {
	case SMS:
		return normalizePhone(address)
	case Email:
		return normalizeEmail(address)
	default:
		return "", fmt.Errorf("unknown channel %q", channel)
	}
}

// normalizePhone returns the international form, such as +905321234567. A number
// without a country code is taken as Turkish.
func normalizePhone(raw string) (string, error) {
	phone := phoneSeparators.Replace(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(phone, "+"):
	case strings.HasPrefix(phone, "00"):
		phone = "+" + phone[2:]
	case strings.HasPrefix(phone, "0"):
		phone = "+90" + phone[1:]
	case strings.HasPrefix(phone, "90") && len(phone) == 12:
		phone = "+" + phone
	default:
		phone = "+90" + phone
	}

	if !phonePattern.MatchString(phone) || strings.HasPrefix(phone, "+90") && len(phone) != 13 {
		return "", fmt.Errorf("invalid phone number %q", raw)
	}
	return phone, nil
}

func normalizeEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	if !emailPattern.MatchString(email) {
		return "", fmt.Errorf("invalid email address %q", raw)
	}
	return strings.ToLower(email), nil
}
