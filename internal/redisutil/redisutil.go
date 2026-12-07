package redisutil

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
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

func wrapValidationErr(sentinel error, reason string) error {
	if sentinel == nil {
		return fmt.Errorf("invalid identifier: %s", reason)
	}
	return fmt.Errorf("%w: %s", sentinel, reason)
}
