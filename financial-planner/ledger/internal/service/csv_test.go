package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ledger/internal/domain"
	"ledger/internal/service"
)

func TestCSV(t *testing.T) {
	text := "amount,category,description,date\n10,еда,\"ланч, чай\",2026-11-02\nbad,еда,,2026-11-03\n20,транспорт,,2026-11-04\n"
	parsed, err := service.ParseCSV(t.Context(), text)
	if err != nil || len(parsed.Transactions) != 2 || len(parsed.Errors) != 1 || parsed.Errors[0].Index != 1 || parsed.Indices[1] != 2 {
		t.Fatalf("parsed=%+v err=%v", parsed, err)
	}
	data, err := service.ExportCSV(t.Context(), parsed.Transactions)
	if err != nil {
		t.Fatal(err)
	}
	roundtrip, err := service.ParseCSV(t.Context(), string(data))
	if err != nil || len(roundtrip.Transactions) != 2 || roundtrip.Transactions[0].Description != "ланч, чай" {
		t.Fatal(err, string(data))
	}
	for _, bad := range []string{"", "amount,amount\n", "amount,category,description,date\n\"broken"} {
		if _, err := service.ParseCSV(t.Context(), bad); !errors.Is(err, service.ErrCSV) {
			t.Fatalf("bad=%q err=%v", bad, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.ParseCSV(ctx, text); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := service.ExportCSV(ctx, []domain.Transaction{{Amount: 1}}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "id,amount,category,description,date\n") {
		t.Fatal(string(data))
	}
}
func TestDetails(t *testing.T) {
	got := service.Details([]domain.ReportSummary{{Category: "Food", Total: 25}, {Category: "Other", Total: 5}}, []domain.Budget{{Category: "Food", Limit: 100}, {Category: "Unused", Limit: 50}})
	if got.Total != 30 || len(got.Categories) != 3 || *got.Categories[0].UsedPercent != 25 || got.Categories[1].Limit != nil || *got.Categories[2].UsedPercent != 0 {
		t.Fatalf("%+v", got)
	}
}
