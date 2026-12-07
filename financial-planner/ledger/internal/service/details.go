package service

import (
	"sort"

	"ledger/internal/domain"
)

type CategoryBudget struct {
	Category           string
	Total              float64
	Limit, UsedPercent *float64
}
type ReportDetails struct {
	Total      float64
	Categories []CategoryBudget
}

// Details compares spending within the requested interval to category limits.
func Details(summary []domain.ReportSummary, budgets []domain.Budget) ReportDetails {
	rows := map[string]*CategoryBudget{}
	response := ReportDetails{Categories: make([]CategoryBudget, 0)}
	for _, row := range summary {
		rows[row.Category] = &CategoryBudget{Category: row.Category, Total: row.Total}
		response.Total += row.Total
	}
	for _, budget := range budgets {
		row := rows[budget.Category]
		if row == nil {
			row = &CategoryBudget{Category: budget.Category}
			rows[budget.Category] = row
		}
		limit := budget.Limit
		percent := row.Total / limit * 100
		row.Limit = &limit
		row.UsedPercent = &percent
	}
	for _, row := range rows {
		response.Categories = append(response.Categories, *row)
	}
	sort.Slice(response.Categories, func(i, j int) bool { return response.Categories[i].Category < response.Categories[j].Category })
	return response
}
