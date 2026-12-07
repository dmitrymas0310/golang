package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	authpb "gateway/auth/v1"
	"gateway/internal/api"
	"gateway/internal/security"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type authStub struct {
	authpb.AuthServiceClient
	err error
}

func (s authStub) Register(ctx context.Context, r *authpb.Credentials, _ ...grpc.CallOption) (*authpb.TokenResponse, error) {
	return &authpb.TokenResponse{AccessToken: "token", TokenType: "Bearer", ExpiresIn: 3600}, s.err
}
func (s authStub) Login(ctx context.Context, r *authpb.Credentials, _ ...grpc.CallOption) (*authpb.TokenResponse, error) {
	return s.Register(ctx, r)
}
func rawAuthHandler(client *rpcClient, auth authStub) http.Handler {
	verifier, _ := security.New(testSecret)
	mux := http.NewServeMux()
	api.NewHandler(client, api.WithAuth(auth, verifier)).RegisterRoutes(mux)
	return api.JSONMiddleware(mux)
}
func TestJWTProtectsAllBusinessRoutes(t *testing.T) {
	client := &rpcClient{}
	h := rawAuthHandler(client, authStub{})
	for _, path := range []string{"/api/transactions", "/api/budgets", "/api/transactions/bulk", "/api/reports/summary", "/api/reports/details", "/api/transactions/import.csv", "/api/transactions/export.csv"} {
		for _, header := range []string{"", "Bearer invalid", "Basic credentials"} {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("Authorization", header)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 401 {
				t.Fatal(path, w.Code)
			}
		}
	}
	if client.calls.Load() != 0 {
		t.Fatal("unauthorized request reached Ledger")
	}
	client.check = func(ctx context.Context, _ proto.Message) {
		md, _ := metadata.FromOutgoingContext(ctx)
		if values := md.Get("authorization"); len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") {
			t.Errorf("authorization not propagated")
		}
	}
	r := httptest.NewRequest("GET", "/api/budgets", nil)
	r.Header.Set("Authorization", "Bearer "+testToken())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || client.calls.Load() != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestAuthHTTPMapping(t *testing.T) {
	for _, tt := range []struct {
		path string
		err  error
		code int
	}{
		{"/auth/register", nil, 201}, {"/auth/login", nil, 200},
		{"/auth/register", status.Error(codes.AlreadyExists, "private"), 409},
		{"/auth/login", status.Error(codes.Unauthenticated, "private"), 401},
		{"/auth/register", status.Error(codes.InvalidArgument, "bad credentials"), 400},
		{"/auth/login", status.Error(codes.Internal, "private"), 500},
	} {
		t.Run(tt.path+strconv.Itoa(tt.code), func(t *testing.T) {
			h := rawAuthHandler(&rpcClient{}, authStub{err: tt.err})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", tt.path, strings.NewReader(`{"email":"user@example.com","password":"password123"}`)))
			if w.Code != tt.code || strings.Contains(w.Body.String(), "private") {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}
