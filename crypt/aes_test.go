package crypt

import (
	"bytes"
	"crypto/aes"
	"encoding/base64"
	"testing"
)

func TestPKCS5UnPaddingStrict(t *testing.T) {
	valid := append([]byte("abc"), bytes.Repeat([]byte{5}, 5)...)
	got, err := pkcs5UnPadding(valid, 8)
	if err != nil || string(got) != "abc" {
		t.Fatalf("valid padding: got %q err=%v", got, err)
	}

	badCases := []struct {
		name string
		data []byte
		bs   int
	}{
		{"empty", nil, 8},
		{"not multiple", []byte("abc"), 8},
		{"zero pad", append(bytes.Repeat([]byte("a"), 7), 0), 8},
		{"pad too large", append(bytes.Repeat([]byte("a"), 7), 9), 8},
		{"mismatch bytes", []byte{'a', 'b', 'c', 3, 3, 3, 4, 4}, 8},
		{"bad block size", append([]byte("abc"), bytes.Repeat([]byte{5}, 5)...), 0},
	}
	for _, c := range badCases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := pkcs5UnPadding(c.data, c.bs); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestAesEcbRoundTripAndBadInput(t *testing.T) {
	const key = "1234567890abcdef"
	enc, err := AesEcbEncrypt("hello aes ecb", key)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := AesEcbDecrypt(enc, key)
	if err != nil {
		t.Fatal(err)
	}
	if dec != "hello aes ecb" {
		t.Fatalf("dec = %q", dec)
	}

	// 非块对齐密文应返回错误而不是 panic
	if _, err := AesEcbDecrypt(base64.StdEncoding.EncodeToString([]byte{1}), key); err == nil {
		t.Fatal("want error for non-block-aligned ciphertext")
	}
	if _, err := AesEcbDecrypt("", key); err == nil {
		t.Fatal("want error for empty ciphertext")
	}
	if _, err := AesEcbDecrypt(enc, "short"); err == nil {
		t.Fatal("want error for invalid key")
	}

	// 构造非法填充块，解密后应返回错误
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for _, badPad := range [][]byte{
		append(make([]byte, 15), 0),
		append(make([]byte, 15), 5),
	} {
		cipherBlock := make([]byte, 16)
		block.Encrypt(cipherBlock, badPad)
		if _, err := AesEcbDecrypt(base64.StdEncoding.EncodeToString(cipherBlock), key); err == nil {
			t.Fatal("want error for invalid padding")
		}
	}
}

func TestGcmRoundTrip(t *testing.T) {
	const key = "1234567890abcdef1234567890abcdef"
	enc, err := GcmEncrypt("hello gcm", key)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := GcmDecrypt(enc, key)
	if err != nil {
		t.Fatal(err)
	}
	if dec != "hello gcm" {
		t.Fatalf("dec = %q", dec)
	}
}
