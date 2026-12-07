package api

import (
"encoding/json"
"io"
"net/http"
"strings"

pb "gateway/auth/v1"
"gateway/internal/security"

"google.golang.org/grpc/codes"
"google.golang.org/grpc/metadata"
"google.golang.org/grpc/status"
)

func WithAuth(client pb.AuthServiceClient, verifier *security.Verifier) Option {
	return func(h *Handler) { h.auth = client; h.verifier = verifier }
}
func (h *Handler) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.verifier == nil {
			writeJSON(w, 401, errorResponse{Error: "authorization required"})
			return
		}
		values := r.Header.Values("Authorization")
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(values) != 1 || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, 401, errorResponse{Error: "authorization required"})
			return
		}
		if _, err := h.verifier.Verify(parts[1]); err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, 401, errorResponse{Error: "invalid or expired token"})
			return
		}
		ctx := metadata.AppendToOutgoingContext(r.Context(), "authorization", "Bearer "+parts[1])
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
func (h *Handler) credentials(w http.ResponseWriter, r *http.Request, register bool) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, errorResponse{Error: "invalid JSON body"})
		return
	}
	var response *pb.TokenResponse
	var err error
	if register {
		response, err = h.auth.Register(r.Context(), &pb.Credentials{Email: input.Email, Password: input.Password})
	} else {
		response, err = h.auth.Login(r.Context(), &pb.Credentials{Email: input.Email, Password: input.Password})
	}
	if status.Code(err) == codes.Unauthenticated {
		writeJSON(w, 401, errorResponse{Error: "invalid email or password"})
		return
	}
	if status.Code(err) == codes.AlreadyExists {
		writeJSON(w, 409, errorResponse{Error: "email already registered"})
		return
	}
	if writeRPCError(w, r, err) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	code := 200
	if register {
		code = 201
	}
	writeJSON(w, code, struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}{response.GetAccessToken(), response.GetTokenType(), response.GetExpiresIn()})
}
