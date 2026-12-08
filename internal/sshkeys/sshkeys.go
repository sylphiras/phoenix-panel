// Package sshkeys parses user SSH public keys the way Pterodactyl does with
// phpseclib: it accepts OpenSSH, RFC 4716 and PEM keys, stores them as
// PKCS#8 PEM and fingerprints them with unpadded base64 SHA-256.
package sshkeys

import (
	"crypto/dsa" //nolint:staticcheck // only to recognise and reject DSA keys
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// MaxLength is UserSSHKey::PUBLIC_KEY_MAX_LENGTH.
const MaxLength = 16384

var prefixes = []string{
	"ssh-rsa ", "ssh-ed25519 ", "ecdsa-sha2-", "sk-ssh-ed25519@openssh.com ", "sk-ecdsa-sha2-nistp256@openssh.com ",
	"-----BEGIN PUBLIC KEY-----", "-----BEGIN RSA PUBLIC KEY-----", "-----BEGIN EC PUBLIC KEY-----",
	"-----BEGIN DSA PUBLIC KEY-----", "---- BEGIN SSH2 PUBLIC KEY ----",
}

// Errors with Pterodactyl's messages.
var (
	ErrInvalid     = errors.New("The public key provided is not valid.")
	ErrDSA         = errors.New("DSA keys are not supported.")
	ErrRSATooShort = errors.New("RSA keys must be at least 2048 bytes in length.")
)

// Key is a parsed public key.
type Key struct {
	PEM         string
	Fingerprint string
}

// Supported mirrors UserSSHKey::isSupportedPublicKeyMaterial.
func Supported(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > MaxLength || strings.Contains(v, "\x00") {
		return false
	}
	for _, p := range prefixes {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	return false
}

// Parse loads a public key.
func Parse(v string) (*Key, error) {
	v = strings.TrimSpace(v)
	if !Supported(v) {
		return nil, ErrInvalid
	}
	pub, err := load(v)
	if err != nil {
		return nil, err
	}
	switch k := pub.(type) {
	case *dsa.PublicKey:
		return nil, ErrDSA
	case *rsa.PublicKey:
		if k.N.BitLen() < 2048 {
			return nil, ErrRSATooShort
		}
	case *ecdsa.PublicKey, ed25519.PublicKey:
	default:
		return nil, ErrInvalid
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, ErrInvalid
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil, ErrInvalid
	}
	sum := sha256.Sum256(sp.Marshal())
	return &Key{PEM: pemCRLF(der), Fingerprint: base64.RawStdEncoding.EncodeToString(sum[:])}, nil
}

func load(v string) (any, error) {
	switch {
	case strings.HasPrefix(v, "-----BEGIN"):
		block, _ := pem.Decode([]byte(v))
		if block == nil {
			return nil, ErrInvalid
		}
		if block.Type == "DSA PUBLIC KEY" {
			return nil, ErrDSA
		}
		if block.Type == "RSA PUBLIC KEY" {
			if k, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
				return k, nil
			}
		}
		k, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, ErrInvalid
		}
		return k, nil
	case strings.HasPrefix(v, "---- BEGIN SSH2 PUBLIC KEY ----"):
		var body strings.Builder
		cont := false
		for _, line := range strings.Split(v, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "----") || line == "" {
				continue
			}
			if cont || strings.Contains(line, ":") {
				cont = strings.HasSuffix(line, "\\")
				continue
			}
			body.WriteString(line)
		}
		raw, err := base64.StdEncoding.DecodeString(body.String())
		if err != nil {
			return nil, ErrInvalid
		}
		return cryptoKey(ssh.ParsePublicKey(raw))
	default:
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(v))
		return cryptoKey(k, err)
	}
}

func cryptoKey(k ssh.PublicKey, err error) (any, error) {
	if err != nil {
		return nil, ErrInvalid
	}
	if k.Type() == ssh.KeyAlgoDSA { //nolint:staticcheck
		return nil, ErrDSA
	}
	ck, ok := k.(ssh.CryptoPublicKey)
	if !ok {
		return nil, ErrInvalid
	}
	return ck.CryptoPublicKey(), nil
}

// pemCRLF encodes like phpseclib: CRLF line endings, no trailing newline.
func pemCRLF(der []byte) string {
	b64 := base64.StdEncoding.EncodeToString(der)
	var sb strings.Builder
	sb.WriteString("-----BEGIN PUBLIC KEY-----\r\n")
	for len(b64) > 64 {
		sb.WriteString(b64[:64] + "\r\n")
		b64 = b64[64:]
	}
	sb.WriteString(b64 + "\r\n-----END PUBLIC KEY-----")
	return sb.String()
}
