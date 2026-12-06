package api

import (
	"fmt"
	"net/url"
	"time"

	"ledger"
)

// reportInterval задаёт включённый интервал календарных дат в UTC.
type reportInterval struct {
	from time.Time
	to   time.Time
}

func parseReportInterval(query url.Values) (reportInterval, error) {
	from, err := time.Parse(time.DateOnly, query.Get("from"))
	if err != nil {
		return reportInterval{}, fmt.Errorf("%w: from must have format YYYY-MM-DD", ledger.ErrInvalidReportRange)
	}
	to, err := time.Parse(time.DateOnly, query.Get("to"))
	if err != nil {
		return reportInterval{}, fmt.Errorf("%w: to must have format YYYY-MM-DD", ledger.ErrInvalidReportRange)
	}
	if from.After(to) {
		return reportInterval{}, fmt.Errorf("%w: from must not be after to", ledger.ErrInvalidReportRange)
	}
	return reportInterval{from: from, to: to}, nil
}

type ReportSummaryResponse map[string]float64

func NewReportSummaryResponse(summary []ledger.ReportSummary) ReportSummaryResponse {
	response := make(ReportSummaryResponse, len(summary))
	for _, row := range summary {
		response[row.Category] = row.Total
	}
	return response
}
