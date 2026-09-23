package auth

import "golang.org/x/crypto/bcrypt"

// HashPasscode creates a password hash suitable for persistent storage.
func HashPasscode(passcode string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(passcode), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}

	return string(hash), nil
}

// ComparePasscode reports whether passcode matches a stored bcrypt hash.
func ComparePasscode(hash, passcode string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(passcode))
}
