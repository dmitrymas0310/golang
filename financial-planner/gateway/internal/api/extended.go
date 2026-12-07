package api

import (
"io"
"net/http"
"strconv"
"time"

pb "gateway/ledger/v1"

"google.golang.org/protobuf/types/known/emptypb"
)

const MaxCSVBytes = 1024 * 1024

func (h *Handler) exportCSV(w http.ResponseWriter, r *http.Request) {
	result, err := h.client.ExportCSV(r.Context(), &emptypb.Empty{})
	if writeRPCError(w, r, err) {
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	w.WriteHeader(200)
	w.Write(result.GetData())
}
func (h *Handler) importCSV(w http.ResponseWriter, r *http.Request) {
	workers := DefaultImportWorkers
	if values, exists := r.URL.Query()["workers"]; exists {
		var err error
		if len(values) == 1 {
			workers, err = strconv.Atoi(values[0])
		}
		if len(values) != 1 || err != nil || workers < 1 || workers > MaxImportWorkers {
			writeJSON(w, 400, errorResponse{Error: "workers must be an integer between 1 and 32"})
			return
		}
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxCSVBytes))
	if err != nil {
		writeJSON(w, 400, errorResponse{Error: "CSV body must be at most 1 MiB"})
		return
	}
	result, err := h.client.ImportCSV(r.Context(), &pb.CSVImportRequest{Csv: string(data), Workers: int32(workers)})
	if writeRPCError(w, r, err) {
		return
	}
	writeJSON(w, 200, newBulkImportResponse(result))
}
func (h *Handler) reportDetails(w http.ResponseWriter, r *http.Request) {
	interval, err := parseReportInterval(r.URL.Query())
	if err != nil {
		writeJSON(w, 400, errorResponse{Error: err.Error()})
		return
	}
	result, err := h.client.GetReportDetails(r.Context(), &pb.ReportSummaryRequest{From: interval.from.Format(time.DateOnly), To: interval.to.Format(time.DateOnly)})
	if writeRPCError(w, r, err) {
		return
	}
	type category struct {
		Category    string   `json:"category"`
		Total       float64  `json:"total"`
		Limit       *float64 `json:"limit"`
		UsedPercent *float64 `json:"used_percent"`
	}
	response := struct {
		Total      float64    `json:"total"`
		Categories []category `json:"categories"`
	}{Total: result.GetTotal(), Categories: make([]category, 0, len(result.GetCategories()))}
	for _, row := range result.GetCategories() {
		response.Categories = append(response.Categories, category{row.GetCategory(), row.GetTotal(), row.Limit, row.UsedPercent})
	}
	writeJSON(w, 200, response)
}
