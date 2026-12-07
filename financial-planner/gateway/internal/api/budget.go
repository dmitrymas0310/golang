package api

import ledgerv1 "gateway/ledger/v1"

type CreateBudgetRequest struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
}

type BudgetResponse struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period"`
}

func (request CreateBudgetRequest) ToProto() *ledgerv1.CreateBudgetRequest {
	return &ledgerv1.CreateBudgetRequest{
		Category: request.Category,
		Limit:    request.Limit,
	}
}

func NewBudgetResponse(budget *ledgerv1.Budget) BudgetResponse {
	return BudgetResponse{
		Category: budget.GetCategory(),
		Limit:    budget.GetLimit(),
		Period:   budget.GetPeriod(),
	}
}
