package security

import (
	"context"
	"testing"
	"time"

	"ledger/internal/domain"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestTransportRequiresVerifiedIdentity(t *testing.T) {
	secret := "test-secret-at-least-thirty-two-bytes"
	v, _ := New(secret)
	id := "11111111111111111111111111111111"
	token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: id, Issuer: "financial-planner-auth", Audience: jwt.ClaimStrings{"financial-planner"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}).SignedString([]byte(secret))
	for _, header := range []string{"", "Bearer invalid", "Basic credentials", "Bearer " + token} {
		ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", header))
		called := false
		_, err := v.Unary(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/ledger.v1.LedgerService/ListTransactions"}, func(ctx context.Context, _ any) (any, error) {
			called = true
			if domain.UserID(ctx) != id {
				t.Error("identity lost")
			}
			return nil, nil
		})
		if header == "Bearer "+token {
			if err != nil || !called {
				t.Fatal(err)
			}
		} else if status.Code(err) != codes.Unauthenticated || called {
			t.Fatal(err)
		}
	}
	if _, err := v.Unary(t.Context(), nil, &grpc.UnaryServerInfo{FullMethod: "/grpc.health.v1.Health/Check"}, func(context.Context, any) (any, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
}
