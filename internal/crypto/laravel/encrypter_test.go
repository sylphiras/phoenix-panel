package laravel

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
)

const testKey = "base64:ZGVhZGJlZWZkZWFkYmVlZmRlYWRiZWVmZGVhZGJlZWY=" // "deadbeef" x4

func TestRoundTrip(t *testing.T) {
	e, err := New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"", "hello", "a daemon token with spaces and \"quotes\"", "ünïcødé"} {
		enc, err := e.EncryptString(in)
		if err != nil {
			t.Fatal(err)
		}
		out, err := e.DecryptString(enc)
		if err != nil {
			t.Fatalf("decrypt %q: %v", in, err)
		}
		if out != in {
			t.Errorf("round trip: got %q want %q", out, in)
		}
	}
}

// TestDecryptLaravelPayload builds a payload by hand, exactly as PHP's
// Encrypter does it, to make sure the format matches and not only our own
// round trip.
func TestDecryptLaravelPayload(t *testing.T) {
	key := []byte("deadbeefdeadbeefdeadbeefdeadbeef")
	iv := []byte("0123456789abcdef")
	plain := []byte(`s:6:"secret";`)
	plain = append(plain, 0x03, 0x03, 0x03) // PKCS7 to 16 bytes

	block, _ := aes.NewCipher(key)
	ct := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, plain)

	ivB64 := base64.StdEncoding.EncodeToString(iv)
	valB64 := base64.StdEncoding.EncodeToString(ct)
	h := hmac.New(sha256.New, key)
	h.Write([]byte(ivB64 + valB64))
	raw, _ := json.Marshal(map[string]string{"iv": ivB64, "value": valB64, "mac": hex.EncodeToString(h.Sum(nil)), "tag": ""})

	e, err := New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.DecryptString(base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got != "secret" {
		t.Errorf("got %q", got)
	}
}

func TestTamperedMAC(t *testing.T) {
	e, _ := New(testKey)
	enc, _ := e.EncryptString("x")
	other, _ := New("base64:" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if _, err := other.DecryptString(enc); err != ErrInvalidPayload {
		t.Errorf("expected ErrInvalidPayload, got %v", err)
	}
}

func TestBadKey(t *testing.T) {
	if _, err := New("base64:c2hvcnQ="); err == nil {
		t.Error("expected error for short key")
	}
}
