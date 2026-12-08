// Package totp implements the time-based one-time passwords Pterodactyl
// uses through pragmarx/google2fa: RFC 6238, SHA-1, 6 digits, 30 seconds.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Period is the key regeneration interval in seconds.
const Period = 30

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateSecret returns a random base32 secret of the given length in
// characters (Google2FA::generateSecretKey; Pterodactyl uses 32).
func GenerateSecret(length int) (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	buf := make([]byte, length)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])&31]
	}
	return string(buf), nil
}

// Code returns the one-time password of secret for a timestamp counter
// (unix time / Period).
func Code(secret string, counter int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimRight(secret, "=")))
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1000000), nil
}

// Counter returns the timestamp counter for t.
func Counter(t time.Time) int64 { return t.Unix() / Period }

// VerifyNewer mirrors Google2FA::verifyKeyNewer: it accepts codes within
// window steps of now, but only for counters after oldCounter (when set),
// so a code cannot be used twice. It returns the matching counter.
func VerifyNewer(secret, code string, oldCounter *int64, window int64, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	cur := Counter(now)
	start := cur - window
	if oldCounter != nil && *oldCounter+1 > start {
		start = *oldCounter + 1
	}
	for c := start; c <= cur+window; c++ {
		want, err := Code(secret, c)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return c, true
		}
	}
	return 0, false
}

// URL is the otpauth:// URL for authenticator apps, built like
// Google2FA::getQRCodeUrl(company, holder, secret).
func URL(company, holder, secret string) string {
	return "otpauth://totp/" + url.PathEscape(company) + ":" + url.PathEscape(holder) +
		"?secret=" + secret + "&issuer=" + url.QueryEscape(company) + "&algorithm=SHA1&digits=6&period=30"
}
