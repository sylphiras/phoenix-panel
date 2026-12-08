package hash

import (
	"strings"
	"testing"
)

func TestMakeAndCheck(t *testing.T) {
	h, err := Make("hunter2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$2y$10$") {
		t.Errorf("hash %q should use $2y$10$", h)
	}
	if !Check("hunter2", h) || Check("wrong", h) {
		t.Error("check failed")
	}
}

func TestCheckPHPHash(t *testing.T) {
	// password_hash('password', PASSWORD_BCRYPT) from PHP.
	const php = "$2y$10$92IXUNpkjO0rOQ5byMi.Ye4oKoEa3Ro9llC/.og/at2.uheWG/igi"
	if !Check("password", php) {
		t.Error("PHP hash did not verify")
	}
}

func TestRandomString(t *testing.T) {
	s := RandomString(32)
	if len(s) != 32 || strings.Trim(s, alnum) != "" {
		t.Errorf("bad random string %q", s)
	}
}
