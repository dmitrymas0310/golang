package api

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	ledgerv1 "gateway/ledger/v1"
)

var ErrInvalidReportRange = errors.New("invalid report date range")

// reportInterval задаёт включённый интервал календарных дат в UTC.
type reportInterval struct {
	from time.Time
	to   time.Time
}

func parseReportInterval(query url.Values) (reportInterval, error) {
	from, err := time.Parse(time.DateOnly, query.Get("from"))
	if err != nil {
		return reportInterval{}, fmt.Errorf("%w: from must have format YYYY-MM-DD", ErrInvalidReportRange)
	}
	to, err := time.Parse(time.DateOnly, query.Get("to"))
	if err != nil {
		return reportInterval{}, fmt.Errorf("%w: to must have format YYYY-MM-DD", ErrInvalidReportRange)
	}
	if from.After(to) {
		return reportInterval{}, fmt.Errorf("%w: from must not be after to", ErrInvalidReportRange)
	}
	return reportInterval{from: from, to: to}, nil
}

type ReportSummaryResponse map[string]float64

func NewReportSummaryResponse(summary *ledgerv1.ReportSummaryResponse) ReportSummaryResponse {
	response := make(ReportSummaryResponse, len(summary.GetTotals()))
	for category, total := range summary.GetTotals() {
		response[category] = total
	}
	return response
}
