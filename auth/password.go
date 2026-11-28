package auth

import (
	"golang.org/x/crypto/bcrypt"
)

// ValidatePassword validates a plaintext password against a stored bcrypt hash.
// For non-empty inputs, comparison is performed by bcrypt; empty inputs return
// false immediately.
func ValidatePassword(storedHash, plain string) bool {
	if storedHash == "" || plain == "" {
		return false
	}

	return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(plain)) == nil
}

// HashPassword hashes a password using bcrypt.
// The salt is generated internally by bcrypt. At most one cost may be passed;
// a non-positive cost also uses bcrypt.DefaultCost. More than one is a
// misconfiguration and panics.
func HashPassword(password string, costs ...int) (string, error) {
	if len(costs) > 1 {
		panic("auth: HashPassword accepts at most one cost")
	}

	cost := bcrypt.DefaultCost
	if len(costs) > 0 && costs[0] > 0 {
		cost = costs[0]
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	return string(hash), err
}
