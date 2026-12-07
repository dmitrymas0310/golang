package domain

import "context"

type identityKey struct{}

func WithUser(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// UserID is set by the authenticated transport. Legacy is reserved for old
// library calls/tests and is never issued by Auth or accepted over gRPC.
func UserID(ctx context.Context) string {
	if id, ok := ctx.Value(identityKey{}).(string); ok && id != "" {
		return id
	}
	return "legacy"
}
