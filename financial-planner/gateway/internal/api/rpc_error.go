package api

import (
	"context"
	"errors"
	"log"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func writeRPCError(w http.ResponseWriter, r *http.Request, err error) bool {
	if contextErr := r.Context().Err(); contextErr != nil {
		writeRequestTimeout(w, contextErr)
		return true
	}
	if err == nil {
		return false
	}
	code := status.Code(err)
	switch {
	case code == codes.Unauthenticated:
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "invalid or expired token"})
	case code == codes.InvalidArgument:
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: status.Convert(err).Message()})
	case code == codes.FailedPrecondition || code == codes.Aborted:
		writeJSON(w, http.StatusConflict, errorResponse{Error: "budget exceeded"})
	case code == codes.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
		writeRequestTimeout(w, context.DeadlineExceeded)
	case code == codes.Canceled || errors.Is(err, context.Canceled):
		writeRequestTimeout(w, context.Canceled)
	default:
		log.Printf("Ledger RPC failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}
	return true
}
