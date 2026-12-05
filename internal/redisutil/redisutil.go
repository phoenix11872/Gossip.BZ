package redisutil

import (
	"encoding/binary"
	"math"
	"strings"
)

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
