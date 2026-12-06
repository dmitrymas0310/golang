package domain

import (
	"errors"
	"math"
	"strings"
	"time"
)

type Transaction struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        string
}

var ErrBudgetExceeded = errors.New("transaction amount exceeds budget limit")

func (tx Transaction) Validate() error {
	if math.IsNaN(tx.Amount) || math.IsInf(tx.Amount, 0) {
		return errors.New("transaction amount must be finite")
	}
	if tx.Amount <= 0 {
		return errors.New("transaction amount must be greater than zero")
	}
	if strings.TrimSpace(tx.Category) == "" {
		return errors.New("transaction category must not be empty")
	}
	if strings.TrimSpace(tx.Date) == "" {
		return errors.New("transaction date must not be empty")
	}
	if _, err := time.Parse(time.DateOnly, tx.Date); err != nil {
		return errors.New("transaction date must have format YYYY-MM-DD")
	}
	return nil
}
