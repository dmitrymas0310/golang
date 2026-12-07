package api

import (
"io"
"net/http"
"net/http/httptest"
"time"

"gateway/internal/security"
pb "gateway/ledger/v1"

"github.com/golang-jwt/jwt/v5"
)

func authorizedHandler(client pb.LedgerServiceClient) *Handler {
	verifier, _ := security.New("test-only-secret-at-least-thirty-two-bytes")
	return NewHandler(client, WithAuth(nil, verifier))
}
func authorizedRequest(method, path string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, path, body)
	token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "11111111111111111111111111111111", Issuer: "financial-planner-auth", Audience: jwt.ClaimStrings{"financial-planner"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}).SignedString([]byte("test-only-secret-at-least-thirty-two-bytes"))
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}
