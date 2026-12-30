package crypt

import (
	"bytes"
	"testing"
)

func TestDESModesRoundTrip(t *testing.T) {
	key := []byte("12345678")
	iv := []byte("87654321")
	msg := []byte("hello des")

	// ECB
	enc := DesEcbEncrypt(msg, key)
	if enc == nil {
		t.Fatal("DesEcbEncrypt returned nil")
	}
	if dec := DesEcbDecrypt(enc, key); !bytes.Equal(dec, msg) {
		t.Fatalf("ECB dec = %q", dec)
	}

	modes := []struct {
		name string
		enc  func([]byte, []byte, []byte) []byte
		dec  func([]byte, []byte, []byte) []byte
	}{
		{"CBC", DesCbcEncrypt, DesCbcDecrypt},
		{"CTR", DesCtrEncrypt, DesCtrDecrypt},
		{"OFB", DesOfbEncrypt, DesOfbDecrypt},
		{"CFB", DesCfbEncrypt, DesCfbDecrypt},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			c := m.enc(msg, key, iv)
			if c == nil {
				t.Fatalf("%s encrypt returned nil", m.name)
			}
			if dec := m.dec(c, key, iv); !bytes.Equal(dec, msg) {
				t.Fatalf("%s dec = %q", m.name, dec)
			}

			// IV 长度错误必须返回 nil 而不是 panic
			if got := m.enc(msg, key, []byte("short")); got != nil {
				t.Fatalf("%s encrypt with bad iv should return nil", m.name)
			}
			if got := m.dec(c, key, []byte("short")); got != nil {
				t.Fatalf("%s decrypt with bad iv should return nil", m.name)
			}
		})
	}
}

func TestDESInvalidInputsReturnNil(t *testing.T) {
	key := []byte("12345678")
	iv := []byte("87654321")

	if DesEcbEncrypt([]byte("x"), []byte("bad")) != nil {
		t.Fatal("ECB encrypt with bad key should return nil")
	}
	if DesEcbDecrypt([]byte{1, 2, 3}, key) != nil {
		t.Fatal("ECB decrypt with bad length should return nil")
	}
	if DesCbcDecrypt([]byte{1, 2, 3}, key, iv) != nil {
		t.Fatal("CBC decrypt with non-block-aligned data should return nil")
	}
	if DesCbcDecrypt(nil, key, iv) != nil {
		t.Fatal("CBC decrypt with empty data should return nil")
	}
}

// 填充不能改写调用方传入切片底层数组的剩余容量
func TestDESPaddingDoesNotMutateInputBackingArray(t *testing.T) {
	key := []byte("12345678")
	backing := make([]byte, 16)
	data := backing[:8]
	copy(data, "abcdefgh")

	if out := DesEcbEncrypt(data, key); out == nil {
		t.Fatal("DesEcbEncrypt returned nil")
	}
	if string(data) != "abcdefgh" {
		t.Fatalf("input mutated: %q", data)
	}
	for i := 8; i < len(backing); i++ {
		if backing[i] != 0 {
			t.Fatalf("backing array tail mutated at %d: %v", i, backing)
		}
	}
}
