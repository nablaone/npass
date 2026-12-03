package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/openpgp"
)

func writeLegacy(t *testing.T, path, pass string, plain []byte) {
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w, err := openpgp.SymmetricallyEncrypt(f, []byte(pass), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(plain)
	w.Close()
	f.Close()
}

func TestMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	writeLegacy(t, path, "secret", []byte(`{"k":{"Key":"k","Login":"l","Password":"p","Description":"d"}}`))

	if err := New(path, "wrong").Load(); err == nil {
		t.Fatal("legacy: wrong password accepted")
	}
	d := New(path, "secret")
	if err := d.Load(); err != nil {
		t.Fatal("legacy load:", err)
	}
	if d.Get("k").Password != "p" {
		t.Fatal("legacy content mismatch")
	}
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !isV2(data) || bytes.Contains(data, []byte(`"Login"`)) {
		t.Fatal("not saved as v2")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatal("temp file left behind")
	}

	d2 := New(path, "secret")
	if err := d2.Load(); err != nil || d2.Get("k").Login != "l" {
		t.Fatal("v2 reload:", err)
	}
	if err := New(path, "wrong").Load(); err == nil {
		t.Fatal("v2: wrong password accepted")
	}
	for _, i := range []int{10, 20, len(data) - 1} { // KDF param, salt, tag
		bad := append([]byte(nil), data...)
		bad[i] ^= 1
		if _, err := decryptV2(bad, "secret"); err == nil {
			t.Fatalf("tamper at %d not detected", i)
		}
	}
}

func TestNewDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new")
	if err := New(path, "x").Save(); err != nil {
		t.Fatal(err)
	}
	if err := New(path, "x").Load(); err != nil {
		t.Fatal(err)
	}
}
