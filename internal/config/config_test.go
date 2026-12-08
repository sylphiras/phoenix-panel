package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPterodactylEnv(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	content := "APP_URL=https://panel.example.com/\nDB_HOST=db\nDB_PORT=3307\nDB_DATABASE=panel\nDB_USERNAME=ptero\nDB_PASSWORD=secret\n"
	if err := os.WriteFile(env, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"APP_URL", "DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}

	cfg, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppURL != "https://panel.example.com" {
		t.Errorf("AppURL = %q", cfg.AppURL)
	}
	if cfg.DB.Host != "db" || cfg.DB.Port != 3307 || cfg.DB.Username != "ptero" {
		t.Errorf("unexpected DB config: %+v", cfg.DB)
	}
	dsn := cfg.DB.DSN(false)
	if !strings.Contains(dsn, "tcp(db:3307)/panel") {
		t.Errorf("DSN = %q", dsn)
	}
}

func TestLoadWindowsEnvFile(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	content := "\xef\xbb\xbfAPP_URL=https://panel.example.com\r\nDB_PASSWORD=\"p w\"\r\nPHOENIX_TLS_ACME=true\r\n"
	if err := os.WriteFile(env, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"APP_URL", "DB_PASSWORD", "PHOENIX_TLS_ACME", "PHOENIX_TLS_CERT", "PHOENIX_TLS_KEY", "PHOENIX_ACME_CACHE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	cfg, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppURL != "https://panel.example.com" || cfg.DB.Password != "p w" {
		t.Errorf("AppURL = %q, password = %q", cfg.AppURL, cfg.DB.Password)
	}
	if !cfg.TLS.Enabled() || cfg.TLS.ACMECacheDir != filepath.Join(dir, "certs") {
		t.Errorf("TLS = %+v", cfg.TLS)
	}
}

func TestLoadTLSNeedsCertAndKey(t *testing.T) {
	t.Setenv("PHOENIX_TLS_CERT", "cert.pem")
	t.Setenv("PHOENIX_TLS_KEY", "")
	os.Unsetenv("PHOENIX_TLS_KEY")
	if _, err := Load(""); err == nil {
		t.Fatal("expected an error when only PHOENIX_TLS_CERT is set")
	}
}
