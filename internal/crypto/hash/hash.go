// Package hash creates and checks password hashes compatible with Laravel's
// bcrypt hasher (PHP password_hash), which writes the $2y$ prefix.
package hash

import (
	"crypto/rand"
	"crypto/subtle"
	"math/big"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// Cost matches Laravel's default BCRYPT_ROUNDS of 10 in Pterodactyl.
const Cost = 10

// Make hashes a password.
func Make(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), Cost)
	if err != nil {
		return "", err
	}
	// $2a$ and $2y$ are the same algorithm; PHP and Laravel expect $2y$.
	return "$2y$" + strings.TrimPrefix(string(h), "$2a$"), nil
}

// Check reports whether password matches hash ($2y$, $2a$ or $2b$).
func Check(password, hash string) bool {
	if strings.HasPrefix(hash, "$2y$") {
		hash = "$2a$" + hash[4:]
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

const alnum = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// RandomString mirrors Laravel's Str::random: alphanumeric characters from a
// cryptographically secure source.
func RandomString(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(alnum)))
	for i := range b {
		k, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		b[i] = alnum[k.Int64()]
	}
	return string(b)
}

// Equal compares two strings in constant time (hash_equals).
func Equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
