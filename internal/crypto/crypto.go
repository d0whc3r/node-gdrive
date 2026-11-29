// Package crypto implements NGDE v1 AES-256-GCM encryption compatible with node-gdrive v3 backups.
package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/crypto/scrypt"
)

const (
	magic         = "NGDE"
	version       = byte(1)
	saltLength    = 16
	ivLength      = 12
	authTagLength = 16
	keyLength     = 32
	headerLength  = len(magic) + 1 + saltLength + ivLength

	// Node.js crypto.scryptSync default parameters (N=16384, r=8, p=1)
	// for 100% binary interoperability with node-gdrive v3 backups.
	scryptN = 16384
	scryptR = 8
	scryptP = 1
)

func deriveKey(passphrase string, salt []byte) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("encryption passphrase must not be empty")
	}
	return scrypt.Key([]byte(passphrase), salt, scryptN, scryptR, scryptP, keyLength)
}

// EncryptBytes encrypts plaintext into the NGDE v1 binary format (AES-256-GCM + scrypt).
func EncryptBytes(plaintext []byte, passphrase string) ([]byte, error) {
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	iv := make([]byte, ivLength)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return nil, fmt.Errorf("generate iv: %w", err)
	}
	return encryptWithParams(plaintext, passphrase, salt, iv)
}

func encryptWithParams(plaintext []byte, passphrase string, salt, iv []byte) ([]byte, error) {
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}

	out := make([]byte, 0, headerLength+len(plaintext)+authTagLength)
	out = append(out, magic...)
	out = append(out, version)
	out = append(out, salt...)
	out = append(out, iv...)
	// Seal appends ciphertext followed by the 16-byte GCM authentication tag,
	// matching Node.js NGDE v1 layout byte-for-byte.
	out = gcm.Seal(out, iv, plaintext, nil)
	return out, nil
}

// DecryptBytes decrypts a payload in the NGDE v1 binary format.
func DecryptBytes(payload []byte, passphrase string) ([]byte, error) {
	if len(payload) < headerLength+authTagLength {
		return nil, errors.New("encrypted payload is too short or corrupted")
	}
	if !bytes.Equal(payload[:len(magic)], []byte(magic)) {
		return nil, errors.New("invalid encrypted file header")
	}
	ver := payload[len(magic)]
	if ver != version {
		return nil, fmt.Errorf("unsupported encryption format version: %d", ver)
	}

	saltStart := len(magic) + 1
	ivStart := saltStart + saltLength
	salt := payload[saltStart:ivStart]
	iv := payload[ivStart:headerLength]
	ciphertextWithTag := payload[headerLength:]

	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}

	plaintext, err := gcm.Open(nil, iv, ciphertextWithTag, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt payload: %w", err)
	}
	return plaintext, nil
}

// EncryptFile encrypts inputPath to outputPath using NGDE v1 with 0600 permissions.
func EncryptFile(inputPath, outputPath, passphrase string) (string, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return "", fmt.Errorf("failed to read %q: %w", inputPath, err)
	}
	encrypted, err := EncryptBytes(data, passphrase)
	if err != nil {
		return "", fmt.Errorf("failed to encrypt file %q: %w", inputPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outputPath, encrypted, 0o600); err != nil {
		_ = os.Remove(outputPath)
		return "", fmt.Errorf("write encrypted file %q: %w", outputPath, err)
	}
	return outputPath, nil
}

// DecryptFile decrypts inputPath to outputPath using NGDE v1 with 0600 permissions.
func DecryptFile(inputPath, outputPath, passphrase string) (string, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return "", fmt.Errorf("failed to read %q: %w", inputPath, err)
	}
	plaintext, err := DecryptBytes(data, passphrase)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt file %q: %w", inputPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outputPath, plaintext, 0o600); err != nil {
		_ = os.Remove(outputPath)
		return "", fmt.Errorf("write decrypted file %q: %w", outputPath, err)
	}
	return outputPath, nil
}
