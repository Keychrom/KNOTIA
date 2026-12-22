package model

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// NewID returns a new KNOTIA URN of the form urn:knotia:<kind>:<random>.
func NewID(kind string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("model: crypto/rand unavailable: " + err.Error())
	}
	return fmt.Sprintf("urn:knotia:%s:%s", kind, hex.EncodeToString(b))
}

// NewUUID returns a random RFC 4122 version 4 UUID.
func NewUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("model: crypto/rand unavailable: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// RandomToken returns a hex-encoded random token of n bytes.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("model: crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}
