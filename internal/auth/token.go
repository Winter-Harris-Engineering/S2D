package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

var tokenRandomRead = rand.Read

func NewToken(bytes int) (raw, hash string, err error) {
	value := make([]byte, bytes)
	if _, err = tokenRandomRead(value); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(value)
	return raw, HashToken(raw), nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func NewUserCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	value := make([]byte, 8)
	if _, err := tokenRandomRead(value); err != nil {
		return "", err
	}
	for i := range value {
		value[i] = alphabet[int(value[i])%len(alphabet)]
	}
	return string(value[:4]) + "-" + string(value[4:]), nil
}

func NormalizeUserCode(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "-", "")
	if len(value) == 8 {
		return value[:4] + "-" + value[4:]
	}
	return value
}
