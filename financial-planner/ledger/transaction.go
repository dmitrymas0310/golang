package ledger

import (
	"context"

	"ledger/internal/domain"
)

// Transaction сохраняет публичное имя доменной сущности для Gateway и CLI.
type Transaction = domain.Transaction

var ErrBudgetExceeded = domain.ErrBudgetExceeded

// AddTransaction сохраняет прежнюю сигнатуру; для получения ID используйте CreateTransaction.
func AddTransaction(tx Transaction) error {
	_, err := CreateTransaction(tx)
	return err
}

func CreateTransaction(tx Transaction) (Transaction, error) {
	connection, err := database()
	if err != nil {
		return Transaction{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	return NewService(connection).AddTransaction(ctx, tx)
}

func ListTransactions() ([]Transaction, error) {
	connection, err := database()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	return NewService(connection).ListTransactions(ctx)
}
