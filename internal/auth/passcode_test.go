package auth

import "testing"

func TestHashPasscode(t *testing.T) {
	passcode := "coffee-with-friends"
	hash, err := HashPasscode(passcode)
	if err != nil {
		t.Fatalf("HashPasscode() error = %v", err)
	}
	if hash == passcode {
		t.Fatal("HashPasscode() returned the plaintext passcode")
	}
	if err := ComparePasscode(hash, passcode); err != nil {
		t.Fatalf("ComparePasscode() correct passcode error = %v", err)
	}
	if err := ComparePasscode(hash, "wrong-passcode"); err == nil {
		t.Fatal("ComparePasscode() wrong passcode error = nil")
	}
}
