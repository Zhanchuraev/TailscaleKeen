package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Only a router-local wrapping key lives on disk. Neither the API token nor
// the encrypted browser record belongs in the panel's configuration or exports.
const adminKeyFile = "admin-browser.key"

var errAdminSaved = errors.New("unavailable administrator credential")

func createAdminKey(path string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".admin-browser-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var key [32]byte
	defer clear(key[:])
	rand.Read(key[:])
	if _, err = f.Write(key[:]); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Publish only a complete key. Racing first-time saves must share it.
	if err := os.Link(f.Name(), path); err != nil && !os.IsExist(err) {
		return err
	}
	return nil
}

func adminCipher(state string, create bool) (cipher.AEAD, error) {
	path := filepath.Join(state, adminKeyFile)
	const flags = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := os.OpenFile(path, flags, 0)
	if os.IsNotExist(err) && create {
		if err = createAdminKey(path); err != nil {
			return nil, err
		}
		f, err = os.OpenFile(path, flags, 0)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var key [32]byte
	defer clear(key[:])
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() != int64(len(key)) {
		return nil, errAdminSaved
	}
	if _, err := io.ReadFull(f, key[:]); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func sealAdminToken(state string, scope []byte, token string) (string, error) {
	box, err := adminCipher(state, true)
	if err != nil {
		return "", err
	}
	plain := []byte(token)
	defer clear(plain)
	return base64.RawURLEncoding.EncodeToString(box.Seal(nil, nil, plain, scope)), nil
}

func openAdminToken(state string, scope []byte, saved string) (string, error) {
	if len(saved) > 5600 || strings.ContainsAny(saved, "\r\n") {
		return "", errAdminSaved
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(saved)
	if err != nil {
		return "", errAdminSaved
	}
	box, err := adminCipher(state, false)
	if err != nil {
		return "", err
	}
	plain, err := box.Open(nil, nil, raw, scope)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	return string(plain), nil
}
