package redisutil

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"unicode"
)

const DefaultMaxIdentifierLen = 128

func Float32ToBlob(values []float32) []byte {
	blob := make([]byte, 4*len(values))
	for i, value := range values {
		binary.LittleEndian.PutUint32(blob[i*4:], math.Float32bits(value))
	}
	return blob
}

func IsIndexExistsErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "index already exists")
}

func ValidateIdentifier(id string, maxLen int, sentinel error) error {
	id = strings.TrimSpace(id)
	if maxLen <= 0 {
		maxLen = DefaultMaxIdentifierLen
	}
	if id == "" {
		return wrapValidationErr(sentinel, "must not be empty")
	}
	if len(id) > maxLen {
		return wrapValidationErr(sentinel, fmt.Sprintf("exceeds max length of %d characters", maxLen))
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return wrapValidationErr(sentinel, fmt.Sprintf("contains disallowed character %q", c))
		}
	}
	return nil
}

func EscapeTagValue(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(v) + 8)
	for _, r := range v {
		switch r {
		case ',', '.', '<', '>', '{', '}', '[', ']', '"', '\'', ':', ';', '!', '@', '#', '$', '%', '^', '&', '*', '(', ')', '-', '+', '=', '~', '|', '/', '\\', ' ':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func EscapeTextTerm(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(v))
	for _, r := range v {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func TokenizeTextTerms(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	fields := strings.FieldsFunc(v, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		term := EscapeTextTerm(f)
		if len(term) < 2 {
			continue
		}
		if _, ok := seen[term]; ok {
			continue
		}
		seen[term] = struct{}{}
		out = append(out, term)
	}
	return out
}

func NormalizeFileNameText(fileName string) string {
	terms := TokenizeTextTerms(fileName)
	return strings.Join(terms, " ")
}

func wrapValidationErr(sentinel error, reason string) error {
	if sentinel == nil {
		return fmt.Errorf("invalid identifier: %s", reason)
	}
	return fmt.Errorf("%w: %s", sentinel, reason)
}
