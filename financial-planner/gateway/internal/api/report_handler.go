package api

import (
	"net/http"
	"time"

	ledgerv1 "gateway/ledger/v1"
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
	summary, err := h.client.GetReportSummary(r.Context(), &ledgerv1.ReportSummaryRequest{From: interval.from.Format(time.DateOnly), To: interval.to.Format(time.DateOnly)})
	if writeRPCError(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, NewReportSummaryResponse(summary))
}
