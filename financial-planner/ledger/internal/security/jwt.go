package security

import (
	"encoding/hex"
	"errors"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

type Verifier struct{ secret []byte }

func New(secret string) (*Verifier, error) {
	if len(secret) < 32 || strings.HasPrefix(secret, "replace-") {
		return nil, errors.New("JWT_SECRET must be a random secret of at least 32 bytes")
	}
	return &Verifier{secret: []byte(secret)}, nil
}
func (v *Verifier) Verify(raw string) (string, error) {
	claims := new(jwt.RegisteredClaims)
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) { return v.secret, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("financial-planner-auth"), jwt.WithAudience("financial-planner"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid {
		return "", errors.New("invalid or expired token")
	}
	id, err := hex.DecodeString(claims.Subject)
	if err != nil || len(id) != 16 {
		return "", errors.New("invalid token subject")
	}
	return claims.Subject, nil
}
