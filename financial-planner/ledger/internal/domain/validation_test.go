package domain_test

import (
	"testing"

	"ledger/internal/domain"
)

func TestValidation(t *testing.T) {
	t.Parallel()
	t.Run("transaction", testTransactionValidate)
	t.Run("budget", testBudgetValidate)
}

func testTransactionValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		amount   float64
		category string
		date     string
		wantErr  bool
	}{
		{"valid transaction", 450, "Food", "2026-10-01", false},
		{"positive fractional amount", 0.01, "Food", "2026-10-01", false},
		{"zero amount", 0, "Food", "2026-10-01", true},
		{"negative amount", -450, "Food", "2026-10-01", true},
		{"empty category", 450, "", "2026-10-01", true},
		{"whitespace category", 450, " \t\n", "2026-10-01", true},
		{"empty date", 450, "Food", "", true},
		{"whitespace date", 450, "Food", " \t\n", true},
		{"invalid date format", 450, "Food", "2026-10", true},
		{"invalid calendar date", 450, "Food", "2026-02-30", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tx := domain.Transaction{
				Amount:   tt.amount,
				Category: tt.category,
				Date:     tt.date,
			}
			err := tx.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, want error = %t", err, tt.wantErr)
			}
		})
	}
}

func testBudgetValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		limit    float64
		category string
		wantErr  bool
	}{
		{"positive limit", 1000, "Food", false},
		{"positive fractional limit", 0.01, "Food", false},
		{"zero limit", 0, "Food", true},
		{"negative limit", -1000, "Food", true},
		{"empty category", 1000, "", true},
		{"whitespace category", 1000, " \t\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			budget := domain.Budget{
				Limit:    tt.limit,
				Category: tt.category,
			}
			err := budget.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, want error = %t", err, tt.wantErr)
			}
		})
	}
}
