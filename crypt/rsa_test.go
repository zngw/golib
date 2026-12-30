package crypt

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"testing"
)

// 非 RSA 密钥必须返回 error，而不是类型断言 panic
func TestLoadNonRSAKeysReturnError(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&ecKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}

	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})

	pubCases := []struct {
		name string
		key  string
	}{
		{"pem", string(pubPEM)},
		{"base64", base64.StdEncoding.EncodeToString(pubDER)},
		{"der", string(pubDER)},
	}
	for _, c := range pubCases {
		t.Run("pub_"+c.name, func(t *testing.T) {
			if _, err := LoadPublicKey(c.key); err == nil {
				t.Fatalf("LoadPublicKey 对非 RSA 公钥应返回错误")
			}
		})
	}

	privCases := []struct {
		name string
		key  string
	}{
		{"pem", string(privPEM)},
		{"base64", base64.StdEncoding.EncodeToString(privDER)},
		{"der", string(privDER)},
	}
	for _, c := range privCases {
		t.Run("priv_"+c.name, func(t *testing.T) {
			if _, err := LoadPrivateKey(c.key); err == nil {
				t.Fatalf("LoadPrivateKey 对非 RSA 私钥应返回错误")
			}
		})
	}
}

func TestRSARoundTripStillWorks(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))

	const msg = "hello rsa"
	enc, err := RSAEncryptWithPublicKey(msg, pubPEM)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := RSADecryptWithPrivateKey(enc, privPEM)
	if err != nil {
		t.Fatal(err)
	}
	if dec != msg {
		t.Fatalf("dec = %q, want %q", dec, msg)
	}

	sign, err := SHA256WithRSASign(msg, privPEM)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := SHA256WithRSAVerify(msg, sign, pubPEM)
	if err != nil || !ok {
		t.Fatalf("verify ok=%v err=%v", ok, err)
	}
}

// 空消息在 OAEP 与 PKCS1v15 下都应能正常加解密
func TestRSAEmptyMessageRoundTrip(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))

	oaepEnc, err := RSAEncryptWithPublicKey("", pubPEM)
	if err != nil {
		t.Fatalf("OAEP encrypt empty: %v", err)
	}
	if got, err := RSADecryptWithPrivateKey(oaepEnc, privPEM); err != nil || got != "" {
		t.Fatalf("OAEP decrypt empty = %q, err=%v", got, err)
	}

	pkcsEnc, err := RSAEncryptWithPKCS1v15("", pubPEM)
	if err != nil {
		t.Fatalf("PKCS1v15 encrypt empty: %v", err)
	}
	if got, err := RSADecryptWithPKCS1v15(pkcsEnc, privPEM); err != nil || got != "" {
		t.Fatalf("PKCS1v15 decrypt empty = %q, err=%v", got, err)
	}
}
