package totp

import (
	"testing"
	"time"
)

// RFC 6238 test vector: secret "12345678901234567890" (SHA-1).
const rfcSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestCodeRFC6238(t *testing.T) {
	cases := map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"}
	for ts, want := range cases {
		got, err := Code(rfcSecret, ts/Period)
		if err != nil || got != want {
			t.Errorf("Code(%d) = %s, %v; want %s", ts, got, err, want)
		}
	}
}

func TestVerifyNewer(t *testing.T) {
	now := time.Unix(1234567890, 0)
	code, _ := Code(rfcSecret, Counter(now)-1)
	c, ok := VerifyNewer(rfcSecret, code, nil, 1, now)
	if !ok || c != Counter(now)-1 {
		t.Fatalf("expected the previous step to verify, got %d %v", c, ok)
	}
	if _, ok := VerifyNewer(rfcSecret, code, &c, 1, now); ok {
		t.Fatal("a code must not verify twice")
	}
	if _, ok := VerifyNewer(rfcSecret, code, nil, 0, now); ok {
		t.Fatal("window 0 must only accept the current step")
	}
}

func TestGenerateSecret(t *testing.T) {
	s, err := GenerateSecret(32)
	if err != nil || len(s) != 32 {
		t.Fatalf("got %q %v", s, err)
	}
	if _, err := Code(s, 1); err != nil {
		t.Fatal(err)
	}
}
