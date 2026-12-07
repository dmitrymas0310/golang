package api

import ledgerv1 "gateway/ledger/v1"

type CreateTransactionRequest struct {
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

type TransactionResponse struct {
	ID          int64   `json:"id"`
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

func (request CreateTransactionRequest) ToProto() *ledgerv1.CreateTransactionRequest {
	return &ledgerv1.CreateTransactionRequest{
		Amount:      request.Amount,
		Category:    request.Category,
		Description: request.Description,
		Date:        request.Date,
	}
}

func NewTransactionResponse(transaction *ledgerv1.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          transaction.GetId(),
		Amount:      transaction.GetAmount(),
		Category:    transaction.GetCategory(),
		Description: transaction.GetDescription(),
		Date:        transaction.GetDate(),
	}
}
