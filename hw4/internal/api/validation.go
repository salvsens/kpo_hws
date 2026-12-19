package api

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	maxUserIDLength      = 64
	maxDescriptionLength = 500
	uuidLength           = 36
	uuidHyphenPos1       = 8
	uuidHyphenPos2       = 13
	uuidHyphenPos3       = 18
	uuidHyphenPos4       = 23
)

// ParseUserID trims whitespace and validates an ASCII user identifier.
func ParseUserID(raw string) (string, error) {
	userID := strings.TrimSpace(raw)
	if len(userID) == 0 || len(userID) > maxUserIDLength {
		return "", ErrInvalidUserID
	}

	for i := range len(userID) {
		if !isUserIDByte(userID[i]) {
			return "", ErrInvalidUserID
		}
	}

	return userID, nil
}

// UserIDFromRequest reads and validates the X-User-Id header from r.
func UserIDFromRequest(r *http.Request) (string, error) {
	return ParseUserID(r.Header.Get(HeaderUserID))
}

// ValidateAmount checks that amount is strictly positive.
func ValidateAmount(amount int64) error {
	if amount <= 0 {
		return ErrInvalidAmount
	}

	return nil
}

// ParseDescription trims whitespace and validates an order description.
func ParseDescription(raw string) (string, error) {
	desc := strings.TrimSpace(raw)
	if !utf8.ValidString(desc) {
		return "", ErrInvalidDescription
	}

	length := utf8.RuneCountInString(desc)
	if length == 0 || length > maxDescriptionLength {
		return "", ErrInvalidDescription
	}

	return desc, nil
}

// ParseUUID validates a canonical 36-character UUID and returns it in lowercase.
func ParseUUID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if len(id) != uuidLength {
		return "", ErrInvalidOrderID
	}

	for i := range len(id) {
		ch := id[i]
		if isUUIDHyphenPosition(i) {
			if ch != '-' {
				return "", ErrInvalidOrderID
			}
			continue
		}

		if !isHexDigit(ch) {
			return "", ErrInvalidOrderID
		}
	}

	return strings.ToLower(id), nil
}

func isUserIDByte(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') ||
		(ch >= 'A' && ch <= 'Z') ||
		(ch >= '0' && ch <= '9') ||
		ch == '.' || ch == '_' || ch == '-'
}

func isUUIDHyphenPosition(pos int) bool {
	return pos == uuidHyphenPos1 ||
		pos == uuidHyphenPos2 ||
		pos == uuidHyphenPos3 ||
		pos == uuidHyphenPos4
}

func isHexDigit(ch byte) bool {
	return (ch >= '0' && ch <= '9') ||
		(ch >= 'a' && ch <= 'f') ||
		(ch >= 'A' && ch <= 'F')
}
