package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"os"
)

// The narrow file interface permits deterministic filesystem fault tests.
type ssoKeyFile interface {
	io.Reader
	io.Writer
	Stat() (os.FileInfo, error)
	Sync() error
	Close() error
}

var openSSOKey = func(path string, flag int, perm os.FileMode) (ssoKeyFile, error) {
	return os.OpenFile(path, flag, perm)
}

var writeSSOKey = func(file ssoKeyFile, key []byte) error {
	n, err := file.Write(key)
	if err != nil {
		return err
	}
	if n != len(key) {
		return io.ErrShortWrite
	}
	return file.Sync()
}

// The encryption key is kept outside SQLite, beside the database on its
// persistent volume. Database exports therefore do not expose the client secret.
func ssoKey(path string, create bool) ([]byte, error) {
	file, err := openSSOKey(path, os.O_RDONLY, 0)
	if errors.Is(err, os.ErrNotExist) && create {
		file, createErr := openSSOKey(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(createErr, os.ErrExist) {
			return ssoKey(path, false)
		}
		if createErr != nil {
			return nil, createErr
		}
		defer file.Close()
		key := make([]byte, 32)
		rand.Read(key)
		if err = writeSSOKey(file, key); err != nil {
			os.Remove(path)
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	// Check the opened file, so replacing the path cannot bypass permissions.
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("SSO encryption key must be a private regular file")
	}
	key, err := io.ReadAll(io.LimitReader(file, 33))
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid SSO encryption key")
	}
	return key, nil
}

func ssoCipher(path string, create bool) (cipher.AEAD, error) {
	key, err := ssoKey(path, create)
	if err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(key) // ssoKey guarantees an AES-256 key.
	return cipher.NewGCMWithRandomNonce(block)
}

func EncryptSSOSecret(path, secret, context string) ([]byte, error) {
	box, err := ssoCipher(path, true)
	if err != nil {
		return nil, err
	}
	return box.Seal(nil, nil, []byte(secret), []byte(context)), nil
}

func DecryptSSOSecret(path string, encrypted []byte, context string) (string, error) {
	box, err := ssoCipher(path, false)
	if err != nil {
		return "", err
	}
	plain, err := box.Open(nil, nil, encrypted, []byte(context))
	return string(plain), err
}
