package crypt

import "testing"

func TestEd25519EmptyMessage(t *testing.T) {
	prv, pub, err := Ed25519GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	sign, err := Ed25519Sign("", prv)
	if err != nil {
		t.Fatalf("sign empty message: %v", err)
	}
	ok, err := Ed25519Verify("", sign, pub)
	if err != nil || !ok {
		t.Fatalf("verify empty message ok=%v err=%v", ok, err)
	}
	ok, err = Ed25519Verify("not empty", sign, pub)
	if err != nil || ok {
		t.Fatalf("verify different message ok=%v err=%v", ok, err)
	}
}
