package crypto

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptDecryptBytesRoundTrip(t *testing.T) {
	plaintext := []byte("sensitive backup payload 1234567890")
	passphrase := "strong-passphrase"

	enc, err := EncryptBytes(plaintext, passphrase)
	if err != nil {
		t.Fatalf("EncryptBytes failed: %v", err)
	}
	if !bytes.HasPrefix(enc, []byte("NGDE\x01")) {
		t.Fatalf("missing NGDE v1 header: %x", enc[:5])
	}

	dec, err := DecryptBytes(enc, passphrase)
	if err != nil {
		t.Fatalf("DecryptBytes failed: %v", err)
	}
	if !bytes.Equal(dec, plaintext) {
		t.Fatalf("decrypted mismatch: got %q, want %q", dec, plaintext)
	}
}

func TestEncryptDecryptEmptyPayload(t *testing.T) {
	enc, err := EncryptBytes([]byte{}, "secret")
	if err != nil {
		t.Fatalf("EncryptBytes empty failed: %v", err)
	}
	dec, err := DecryptBytes(enc, "secret")
	if err != nil {
		t.Fatalf("DecryptBytes empty failed: %v", err)
	}
	if len(dec) != 0 {
		t.Fatalf("expected empty plaintext, got %d bytes", len(dec))
	}
}

func TestDecryptRejectsTamperingAndWrongKey(t *testing.T) {
	enc, err := EncryptBytes([]byte("hello world"), "correct-key")
	if err != nil {
		t.Fatalf("EncryptBytes failed: %v", err)
	}

	if _, err := DecryptBytes(enc, "wrong-key"); err == nil {
		t.Fatal("expected error with wrong passphrase")
	}

	tampered := append([]byte(nil), enc...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := DecryptBytes(tampered, "correct-key"); err == nil {
		t.Fatal("expected error with tampered auth tag")
	}

	badMagic := append([]byte(nil), enc...)
	badMagic[0] = 'X'
	if _, err := DecryptBytes(badMagic, "correct-key"); err == nil {
		t.Fatal("expected error with invalid magic")
	}

	badVersion := append([]byte(nil), enc...)
	badVersion[4] = 2
	if _, err := DecryptBytes(badVersion, "correct-key"); err == nil {
		t.Fatal("expected error with unsupported version")
	}

	if _, err := DecryptBytes([]byte("short"), "correct-key"); err == nil {
		t.Fatal("expected error with short payload")
	}

	if _, err := EncryptBytes([]byte("x"), ""); err == nil {
		t.Fatal("expected error with empty passphrase")
	}
}

func TestEncryptDecryptFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "plain.txt")
	encPath := filepath.Join(dir, "sub", "plain.txt.enc")
	decPath := filepath.Join(dir, "out", "plain.txt")

	original := []byte("file backup content\nline 2\n")
	if err := os.WriteFile(src, original, 0o600); err != nil {
		t.Fatalf("write src: %v", err)
	}

	if _, err := EncryptFile(src, encPath, "file-secret"); err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}
	if _, err := DecryptFile(encPath, decPath, "file-secret"); err != nil {
		t.Fatalf("DecryptFile: %v", err)
	}

	got, err := os.ReadFile(decPath)
	if err != nil {
		t.Fatalf("read dec: %v", err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("file content mismatch: got %q, want %q", got, original)
	}
}
