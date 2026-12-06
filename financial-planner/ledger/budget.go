package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"ledger/internal/domain"
)

// Budget сохраняет публичное имя доменной сущности для Gateway и CLI.
type Budget = domain.Budget

func SetBudget(budget Budget) error {
	connection, err := database()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	return NewService(connection).SetBudget(ctx, budget)
}

func ListBudgets() ([]Budget, error) {
	connection, err := database()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	return NewService(connection).ListBudgets(ctx)
}

func LoadBudgets(r io.Reader) error {
	var loadedBudgets []Budget

	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&loadedBudgets); err != nil {
		return fmt.Errorf("failed to read or parse budgets: %w", err)
	}

	for _, budget := range loadedBudgets {
		if err := SetBudget(budget); err != nil {
			return fmt.Errorf("failed to set budget for category %q: %w", budget.Category, err)
		}
	}

	return nil
}
