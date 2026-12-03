package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/openpgp"
)

// File format v2 (the only format written):
//
//	magic    [8]byte  "NPASSv2\n"
//	time     uint32   Argon2id iterations      (big endian)
//	memory   uint32   Argon2id memory in KiB   (big endian)
//	threads  uint8    Argon2id parallelism
//	salt     [16]byte
//	nonce    [24]byte XChaCha20-Poly1305 nonce
//	ciphertext ...    (plaintext JSON + 16 byte tag)
//
// The whole header is authenticated as additional data, so tampering
// with the KDF parameters or salt makes decryption fail.
//
// Files without the magic are treated as the legacy OpenPGP
// symmetric format (AES-128) and can only be read.

var v2Magic = []byte("NPASSv2\n")

const (
	v2SaltLen   = 16
	v2HeaderLen = 8 + 4 + 4 + 1 + v2SaltLen + chacha20poly1305.NonceSizeX

	// Parameters used for new files.
	argonTime    = 3
	argonMemory  = 64 * 1024 // 64 MiB
	argonThreads = 4

	// Upper bounds accepted when reading, so a crafted file can't make
	// us allocate unbounded memory or spin forever.
	maxArgonTime   = 64
	maxArgonMemory = 4 * 1024 * 1024 // 4 GiB
)

var errWrongPassword = errors.New("invalid password or corrupted file")

func isV2(data []byte) bool {
	return bytes.HasPrefix(data, v2Magic)
}

func encryptV2(plaintext []byte, password string) ([]byte, error) {
	header := make([]byte, v2HeaderLen)
	copy(header, v2Magic)
	binary.BigEndian.PutUint32(header[8:], argonTime)
	binary.BigEndian.PutUint32(header[12:], argonMemory)
	header[16] = argonThreads
	saltAndNonce := header[17:]
	if _, err := io.ReadFull(rand.Reader, saltAndNonce); err != nil {
		return nil, fmt.Errorf("reading random bytes: %s", err)
	}
	salt := header[17 : 17+v2SaltLen]
	nonce := header[17+v2SaltLen:]

	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, chacha20poly1305.KeySize)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}

	return aead.Seal(header, nonce, plaintext, header), nil
}

func decryptV2(data []byte, password string) ([]byte, error) {
	if len(data) < v2HeaderLen+chacha20poly1305.Overhead || !isV2(data) {
		return nil, errors.New("file is truncated or not in v2 format")
	}
	header := data[:v2HeaderLen]
	t := binary.BigEndian.Uint32(header[8:])
	m := binary.BigEndian.Uint32(header[12:])
	p := header[16]
	if t == 0 || t > maxArgonTime || m < 8*uint32(p) || m > maxArgonMemory || p == 0 {
		return nil, fmt.Errorf("unsupported key derivation parameters (t=%d m=%d p=%d)", t, m, p)
	}
	salt := header[17 : 17+v2SaltLen]
	nonce := header[17+v2SaltLen:]

	key := argon2.IDKey([]byte(password), salt, t, m, p, chacha20poly1305.KeySize)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}

	plaintext, err := aead.Open(nil, nonce, data[v2HeaderLen:], header)
	if err != nil {
		return nil, errWrongPassword
	}
	return plaintext, nil
}

// decryptLegacy reads the old OpenPGP symmetrically encrypted format.
func decryptLegacy(data []byte, password string) ([]byte, error) {
	var tries int
	prompt := func(keys []openpgp.Key, symmetric bool) ([]byte, error) {
		if tries > 0 {
			return nil, errWrongPassword
		}
		tries++
		return []byte(password), nil
	}

	md, err := openpgp.ReadMessage(bytes.NewReader(data), nil, prompt, nil)
	if err != nil {
		return nil, err
	}

	// Reading to the end also verifies the integrity check (MDC); a
	// mismatch is returned as an error here.
	return io.ReadAll(md.UnverifiedBody)
}
