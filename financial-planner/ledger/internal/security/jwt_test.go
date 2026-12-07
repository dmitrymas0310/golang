package security

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerify(t *testing.T) {
	secret := "test-secret-at-least-thirty-two-bytes"
	v, _ := New(secret)
	for _, name := range []string{"valid", "wrong algorithm", "expired", "missing expiry", "wrong issuer", "wrong audience", "bad subject", "wrong signature"} {
		t.Run(name, func(t *testing.T) {
			claims := jwt.RegisteredClaims{Subject: "11111111111111111111111111111111", Issuer: "financial-planner-auth", Audience: jwt.ClaimStrings{"financial-planner"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}
			method := jwt.SigningMethodHS256
			key := secret
			switch name {
			case "wrong algorithm":
				method = jwt.SigningMethodHS384
			case "expired":
				claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
			case "missing expiry":
				claims.ExpiresAt = nil
			case "wrong issuer":
				claims.Issuer = "other"
			case "wrong audience":
				claims.Audience = nil
			case "bad subject":
				claims.Subject = "legacy"
			case "wrong signature":
				key = "different-signing-secret"
			}
			token, _ := jwt.NewWithClaims(method, claims).SignedString([]byte(key))
			_, err := v.Verify(token)
			if (err == nil) != (name == "valid") {
				t.Fatalf("verify: %v", err)
			}
		})
	}
}
