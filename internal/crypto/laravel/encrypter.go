// Package laravel implements Laravel's Illuminate\Encryption\Encrypter
// (AES-256-CBC with an HMAC-SHA256 MAC) so Phoenix can read and write the
// values Pterodactyl stored encrypted with its APP_KEY, such as node daemon
// tokens, database host passwords and TOTP secrets.
package laravel

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalidPayload is returned when a value is not a valid Laravel payload
// or its MAC does not match.
var ErrInvalidPayload = errors.New("laravel: invalid encrypted payload")

// Encrypter encrypts and decrypts values compatible with Laravel's encrypter.
type Encrypter struct {
	key []byte
}

type payload struct {
	IV    string `json:"iv"`
	Value string `json:"value"`
	MAC   string `json:"mac"`
	Tag   string `json:"tag"`
}

// New builds an Encrypter from an APP_KEY value, which is either
// "base64:<key>" or a raw 32 byte string.
func New(appKey string) (*Encrypter, error) {
	key := []byte(appKey)
	if rest, ok := strings.CutPrefix(appKey, "base64:"); ok {
		decoded, err := base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return nil, fmt.Errorf("laravel: APP_KEY is not valid base64: %w", err)
		}
		key = decoded
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("laravel: APP_KEY must be 32 bytes for AES-256-CBC, got %d", len(key))
	}
	return &Encrypter{key: key}, nil
}

// EncryptString encrypts s the way Laravel's encrypt($s) does (PHP-serialized),
// which is what Pterodactyl uses for the values it stores.
func (e *Encrypter) EncryptString(s string) (string, error) {
	return e.encrypt([]byte(phpSerializeString(s)))
}

// DecryptString decrypts a payload. Both serialized (encrypt()) and raw
// (encryptString()) payloads are accepted.
func (e *Encrypter) DecryptString(encoded string) (string, error) {
	plain, err := e.decrypt(encoded)
	if err != nil {
		return "", err
	}
	if s, ok := phpUnserializeString(string(plain)); ok {
		return s, nil
	}
	return string(plain), nil
}

func (e *Encrypter) encrypt(plain []byte) (string, error) {
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(e.key)
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad(plain, aes.BlockSize)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)

	p := payload{
		IV:    base64.StdEncoding.EncodeToString(iv),
		Value: base64.StdEncoding.EncodeToString(out),
	}
	p.MAC = e.mac(p.IV, p.Value)
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

func (e *Encrypter) decrypt(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrInvalidPayload
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ErrInvalidPayload
	}
	expected := e.mac(p.IV, p.Value)
	if !hmac.Equal([]byte(expected), []byte(p.MAC)) {
		return nil, ErrInvalidPayload
	}
	iv, err := base64.StdEncoding.DecodeString(p.IV)
	if err != nil || len(iv) != aes.BlockSize {
		return nil, ErrInvalidPayload
	}
	data, err := base64.StdEncoding.DecodeString(p.Value)
	if err != nil || len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, ErrInvalidPayload
	}
	block, err := aes.NewCipher(e.key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	return pkcs7Unpad(out, aes.BlockSize)
}

func (e *Encrypter) mac(iv, value string) string {
	h := hmac.New(sha256.New, e.key)
	h.Write([]byte(iv + value))
	return hex.EncodeToString(h.Sum(nil))
}

func pkcs7Pad(b []byte, size int) []byte {
	n := size - len(b)%size
	return append(b, bytes.Repeat([]byte{byte(n)}, n)...)
}

func pkcs7Unpad(b []byte, size int) ([]byte, error) {
	if len(b) == 0 || len(b)%size != 0 {
		return nil, ErrInvalidPayload
	}
	n := int(b[len(b)-1])
	if n == 0 || n > size || n > len(b) {
		return nil, ErrInvalidPayload
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, ErrInvalidPayload
		}
	}
	return b[:len(b)-n], nil
}

// phpSerializeString mirrors PHP's serialize() for a string: s:<len>:"<s>";
func phpSerializeString(s string) string {
	return "s:" + strconv.Itoa(len(s)) + ":\"" + s + "\";"
}

func phpUnserializeString(s string) (string, bool) {
	rest, ok := strings.CutPrefix(s, "s:")
	if !ok {
		return "", false
	}
	lenStr, rest, ok := strings.Cut(rest, ":")
	if !ok {
		return "", false
	}
	n, err := strconv.Atoi(lenStr)
	if err != nil || n < 0 || len(rest) != n+3 || rest[0] != '"' || rest[n+1:] != "\";" {
		return "", false
	}
	return rest[1 : n+1], true
}
