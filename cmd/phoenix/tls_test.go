package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeCert(t *testing.T, dir, cn string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	cert, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	return cert, keyFile
}

func TestCertReloader(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeCert(t, dir, "one")
	r := &certReloader{cert: cert, key: key}
	c1, err := r.get()
	if err != nil {
		t.Fatal(err)
	}
	// A renewal with a newer modification time is picked up.
	writeCert(t, dir, "two")
	later := time.Now().Add(time.Minute)
	os.Chtimes(cert, later, later)
	r.checked = time.Time{}
	c2, err := r.get()
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(c2.Certificate[0])
	if c1 == c2 || leaf.Subject.CommonName != "two" {
		t.Fatalf("certificate was not reloaded (CN %q)", leaf.Subject.CommonName)
	}
	// A broken file keeps the last good certificate.
	os.WriteFile(cert, []byte("garbage"), 0o600)
	later = later.Add(time.Minute)
	os.Chtimes(cert, later, later)
	r.checked = time.Time{}
	if c3, err := r.get(); err != nil || c3 != c2 {
		t.Fatalf("got %v, %v", c3, err)
	}
}

func TestRedirectToHTTPS(t *testing.T) {
	w := httptest.NewRecorder()
	redirectToHTTPS(w, httptest.NewRequest(http.MethodGet, "http://panel.example.com:80/server/abc?x=1", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "https://panel.example.com/server/abc?x=1" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
}
