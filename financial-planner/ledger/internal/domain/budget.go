package domain

import (
	"errors"
	"math"
	"strings"
)

type Budget struct {
	Category string
	Limit    float64
	Period   string
}

func (budget Budget) Validate() error {
	if math.IsNaN(budget.Limit) || math.IsInf(budget.Limit, 0) {
		return errors.New("budget limit must be finite")
	}
	if budget.Limit <= 0 {
		return errors.New("budget limit must be greater than zero")
	}
	if strings.TrimSpace(budget.Category) == "" {
		return errors.New("budget category must not be empty")
	}
	return nil
}
