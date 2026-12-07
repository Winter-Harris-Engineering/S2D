package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSSOSecretRoundTripAndKeyPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sso-key")
	const aad = "tenant-id:client-id"
	var originalKey []byte
	for _, secret := range []string{"client-secret+&=DO-NOT-EXPOSE", "", "Unicode 秘密\x00\xff"} {
		t.Run(fmt.Sprintf("%d bytes", len(secret)), func(t *testing.T) {
			first, err := EncryptSSOSecret(path, secret, aad)
			if err != nil {
				t.Fatal(err)
			}
			key, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(key) != 32 || bytes.Equal(key, make([]byte, 32)) || info.Mode().Perm() != 0600 {
				t.Fatalf("key must be random AES-256 in mode 0600: length %d, mode %v", len(key), info.Mode())
			}
			if originalKey == nil {
				originalKey = key
			} else if !bytes.Equal(key, originalKey) {
				t.Fatal("existing key was replaced")
			}
			if len(first) != 12+len(secret)+16 || (secret != "" && bytes.Contains(first, []byte(secret))) {
				t.Fatal("ciphertext must contain nonce, encrypted secret and authentication tag")
			}
			second, err := EncryptSSOSecret(path, secret, aad)
			if err != nil || bytes.Equal(first, second) || bytes.Equal(first[:12], second[:12]) {
				t.Fatalf("repeated encryption must use distinct random nonces: %v", err)
			}
			for _, encrypted := range [][]byte{first, second} {
				plain, err := DecryptSSOSecret(path, encrypted, aad)
				if err != nil || plain != secret {
					t.Fatalf("roundtrip = %q, %v", plain, err)
				}
			}
			// Independently decode the persisted format with standard AES-GCM.
			block, err := aes.NewCipher(key)
			if err != nil {
				t.Fatal(err)
			}
			gcm, err := cipher.NewGCM(block)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := gcm.Open(nil, first[:12], first[12:], []byte(aad))
			if err != nil || string(plain) != secret {
				t.Fatalf("independent AES-GCM decrypt = %q, %v", plain, err)
			}
		})
	}
	// A fresh file read after all encryptions still decrypts the existing data.
	if got, err := ssoKey(path, false); err != nil || !bytes.Equal(got, originalKey) {
		t.Fatalf("reloaded key differs: %v", err)
	}
	otherPath := filepath.Join(t.TempDir(), "other-key")
	if _, err := EncryptSSOSecret(otherPath, "secret", aad); err != nil {
		t.Fatal(err)
	}
	otherKey, err := os.ReadFile(otherPath)
	if err != nil || bytes.Equal(otherKey, originalKey) {
		t.Fatalf("independent files must have independent keys: %v", err)
	}
}

func TestSSOSecretAuthenticatesCiphertextAndContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sso-key")
	const secret, aad = "sensitive client secret", "tenant:client"
	encrypted, err := EncryptSSOSecret(path, secret, aad)
	if err != nil {
		t.Fatal(err)
	}
	for _, context := range []string{"different-tenant:client", "tenant:different-client", "", "tenant:client\x00"} {
		t.Run("AAD/"+context, func(t *testing.T) {
			if plain, err := DecryptSSOSecret(path, encrypted, context); err == nil || plain != "" {
				t.Fatalf("changed context disclosed plaintext %q: %v", plain, err)
			}
		})
	}
	for _, offset := range []int{0, 11, 12, len(encrypted) - 17, len(encrypted) - 1} {
		t.Run(fmt.Sprintf("tamper byte %d", offset), func(t *testing.T) {
			altered := bytes.Clone(encrypted)
			altered[offset] ^= 0x80
			if plain, err := DecryptSSOSecret(path, altered, aad); err == nil || plain != "" {
				t.Fatalf("tampered ciphertext disclosed plaintext %q: %v", plain, err)
			}
		})
	}
	for size := 0; size < len(encrypted); size++ {
		if plain, err := DecryptSSOSecret(path, encrypted[:size], aad); err == nil || plain != "" {
			t.Fatalf("truncation at %d disclosed plaintext %q: %v", size, plain, err)
		}
	}
	if plain, err := DecryptSSOSecret(path, append(bytes.Clone(encrypted), 0), aad); err == nil || plain != "" {
		t.Fatalf("appended ciphertext disclosed plaintext %q: %v", plain, err)
	}
	otherPath := filepath.Join(t.TempDir(), "other-key")
	if _, err := EncryptSSOSecret(otherPath, secret, aad); err != nil {
		t.Fatal(err)
	}
	if plain, err := DecryptSSOSecret(otherPath, encrypted, aad); err == nil || plain != "" {
		t.Fatalf("wrong key disclosed plaintext %q: %v", plain, err)
	}
}

func TestSSOSecretMissingAndInvalidKeys(t *testing.T) {
	t.Run("decryption never creates a missing key", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing-key")
		if plain, err := DecryptSSOSecret(path, []byte("ciphertext"), "context"); plain != "" || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing key = %q, %v", plain, err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("decryption created a key: %v", err)
		}
	})
	t.Run("deleted key cannot decrypt previous secrets", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "key")
		ciphertext, err := EncryptSSOSecret(path, "secret", "context")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if plain, err := DecryptSSOSecret(path, ciphertext, "context"); plain != "" || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing original key = %q, %v", plain, err)
		}
	})
	for _, size := range []int{0, 16, 24, 31, 33, 4096} {
		t.Run(fmt.Sprintf("invalid key size %d", size), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "key")
			original := bytes.Repeat([]byte{0x42}, size)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if encrypted, err := EncryptSSOSecret(path, "secret", "context"); encrypted != nil || err == nil || err.Error() != "invalid SSO encryption key" {
				t.Fatalf("invalid key accepted: %x, %v", encrypted, err)
			}
			if plain, err := DecryptSSOSecret(path, []byte("ciphertext"), "context"); plain != "" || err == nil {
				t.Fatalf("invalid decryption key accepted: %q, %v", plain, err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, original) {
				t.Fatalf("invalid key overwritten: %v", err)
			}
		})
	}
	t.Run("missing parent directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "absent", "key")
		if encrypted, err := EncryptSSOSecret(path, "secret", "context"); encrypted != nil || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing directory = %x, %v", encrypted, err)
		}
	})
	t.Run("directory is not a key", func(t *testing.T) {
		if encrypted, err := EncryptSSOSecret(t.TempDir(), "secret", "context"); encrypted != nil || err == nil || err.Error() != "SSO encryption key must be a private regular file" {
			t.Fatalf("directory accepted as key: %x, %v", encrypted, err)
		}
	})
}

func TestSSOKeyPermissions(t *testing.T) {
	for _, mode := range []os.FileMode{0400, 0600, 0640, 0604, 0620, 0602, 0610, 0601, 0644, 0666} {
		t.Run(fmt.Sprintf("%04o", mode), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "key")
			key := bytes.Repeat([]byte{0x42}, 32)
			if err := os.WriteFile(path, key, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			encrypted, err := EncryptSSOSecret(path, "secret", "context")
			if mode&0077 != 0 {
				if encrypted != nil || err == nil || err.Error() != "SSO encryption key must be a private regular file" {
					t.Fatalf("unsafe permissions accepted: %x, %v", encrypted, err)
				}
				if plain, err := DecryptSSOSecret(path, []byte("ciphertext"), "context"); plain != "" || err == nil {
					t.Fatalf("unsafe decrypt permissions accepted: %q, %v", plain, err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if plain, err := DecryptSSOSecret(path, encrypted, "context"); plain != "secret" || err != nil {
					t.Fatalf("private key roundtrip = %q, %v", plain, err)
				}
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, key) {
				t.Fatalf("existing key overwritten: %v", err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("permissions silently altered: %v", err)
			}
		})
	}
}

// Faults wrap a real file, keeping actual creation, permissions and cleanup in play.
type faultSSOKeyFile struct {
	*os.File
	readErr, statErr, writeErr, syncErr error
	shortWrite                          bool
	closed                              bool
	readBytes                           int
}

func (f *faultSSOKeyFile) Read(p []byte) (int, error) {
	if f.readErr != nil {
		return 0, f.readErr
	}
	n, err := f.File.Read(p)
	f.readBytes += n
	return n, err
}
func (f *faultSSOKeyFile) Stat() (os.FileInfo, error) {
	if f.statErr != nil {
		return nil, f.statErr
	}
	return f.File.Stat()
}
func (f *faultSSOKeyFile) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	if f.shortWrite {
		return f.File.Write(p[:len(p)-1])
	}
	return f.File.Write(p)
}
func (f *faultSSOKeyFile) Sync() error {
	if f.syncErr != nil {
		return f.syncErr
	}
	return f.File.Sync()
}
func (f *faultSSOKeyFile) Close() error { f.closed = true; return f.File.Close() }

func TestSSOKeyFilesystemFaults(t *testing.T) {
	fault := errors.New("injected filesystem failure")
	for _, operation := range []string{"read open", "create open", "stat", "read", "write", "short write", "sync"} {
		t.Run(operation, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "key")
			existing := operation == "read open" || operation == "stat" || operation == "read"
			originalKey := bytes.Repeat([]byte{0x42}, 32)
			if existing {
				if err := os.WriteFile(path, originalKey, 0600); err != nil {
					t.Fatal(err)
				}
			}
			originalOpen := openSSOKey
			t.Cleanup(func() { openSSOKey = originalOpen })
			var opened *faultSSOKeyFile
			openSSOKey = func(name string, flag int, mode os.FileMode) (ssoKeyFile, error) {
				if operation == "read open" && flag == os.O_RDONLY {
					return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
				}
				if operation == "create open" && flag&os.O_CREATE != 0 {
					return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
				}
				file, err := os.OpenFile(name, flag, mode)
				if err != nil {
					return nil, err
				}
				opened = &faultSSOKeyFile{File: file}
				switch operation {
				case "stat":
					opened.statErr = fault
				case "read":
					opened.readErr = fault
				case "write":
					opened.writeErr = fault
				case "short write":
					opened.shortWrite = true
				case "sync":
					opened.syncErr = fault
				}
				return opened, nil
			}
			want := fault
			if operation == "short write" {
				want = io.ErrShortWrite
			}
			if operation == "read open" || operation == "create open" {
				want = os.ErrPermission
			}
			if encrypted, err := EncryptSSOSecret(path, "secret", "context"); encrypted != nil || !errors.Is(err, want) {
				t.Fatalf("filesystem fault not propagated: %x, %v; want %v", encrypted, err, want)
			}
			if opened != nil && !opened.closed {
				t.Fatal("key file descriptor leaked")
			}
			if existing {
				if key, err := os.ReadFile(path); err != nil || !bytes.Equal(key, originalKey) {
					t.Fatalf("failure changed existing key: %v", err)
				}
			} else {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("failure left a partial or unsynced key: %v", err)
				}
				// A failed write must leave the path usable for a complete retry.
				openSSOKey = originalOpen
				if _, err := EncryptSSOSecret(path, "secret", "context"); err != nil {
					t.Fatalf("retry after failed key creation: %v", err)
				}
			}
		})
	}
}

func TestSSOKeyConcurrentCreatorWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	winner := bytes.Repeat([]byte{0x37}, 32)
	originalOpen := openSSOKey
	t.Cleanup(func() { openSSOKey = originalOpen })
	var calls int
	openSSOKey = func(name string, flag int, mode os.FileMode) (ssoKeyFile, error) {
		calls++
		if calls == 1 {
			if flag != os.O_RDONLY {
				t.Fatalf("initial open flags = %d", flag)
			}
			// Publish a complete competing key between the failed read and O_EXCL.
			if err := os.WriteFile(name, winner, 0600); err != nil {
				t.Fatal(err)
			}
			return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
		}
		if calls == 2 && (flag != os.O_WRONLY|os.O_CREATE|os.O_EXCL || mode != 0600) {
			t.Fatal("creation must be exclusive and private")
		}
		return originalOpen(name, flag, mode)
	}
	key, err := ssoKey(path, true)
	if err != nil || !bytes.Equal(key, winner) || calls != 3 {
		t.Fatalf("competing creator not reused: %v, %d opens", err, calls)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, winner) {
		t.Fatalf("competing key overwritten: %v", err)
	}
}

func TestSSOKeyReadIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, bytes.Repeat([]byte{0x42}, 1024*1024), 0600); err != nil {
		t.Fatal(err)
	}
	originalOpen := openSSOKey
	t.Cleanup(func() { openSSOKey = originalOpen })
	var opened *faultSSOKeyFile
	openSSOKey = func(name string, flag int, mode os.FileMode) (ssoKeyFile, error) {
		file, err := os.OpenFile(name, flag, mode)
		if err != nil {
			return nil, err
		}
		opened = &faultSSOKeyFile{File: file}
		return opened, nil
	}
	if key, err := ssoKey(path, false); key != nil || err == nil || err.Error() != "invalid SSO encryption key" {
		t.Fatalf("oversized key accepted: %v", err)
	}
	if opened.readBytes != 33 || !opened.closed {
		t.Fatalf("key reader consumed %d bytes, closed=%v", opened.readBytes, opened.closed)
	}
}
