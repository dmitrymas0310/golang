package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"ledger"
)

func (h *Handler) reportSummary(w http.ResponseWriter, r *http.Request) {
	if err := r.Context().Err(); err != nil {
		writeRequestTimeout(w, err)
		return
	}
	interval, err := parseReportInterval(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	summary, err := h.service.GetReportSummary(r.Context(), interval.from.Format(time.DateOnly), interval.to.Format(time.DateOnly))
	if contextErr := r.Context().Err(); contextErr != nil {
		writeRequestTimeout(w, contextErr)
		return
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			writeRequestTimeout(w, err)
			return
		}
		if errors.Is(err, ledger.ErrInvalidReportRange) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		log.Printf("failed to get report summary: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
		return
	}
	writeJSON(w, http.StatusOK, NewReportSummaryResponse(summary))
}
