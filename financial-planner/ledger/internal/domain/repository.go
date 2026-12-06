package domain

import (
	"context"
	"errors"
)

// ErrBudgetNotFound означает, что для категории бюджет не задан.
var ErrBudgetNotFound = errors.New("budget not found")

// BudgetRepository описывает хранение бюджетов независимо от способа хранения.
type BudgetRepository interface {
	// Upsert добавляет бюджет или обновляет существующий для той же категории.
	Upsert(ctx context.Context, budget Budget) error
	// GetByCategory возвращает ErrBudgetNotFound, если бюджета категории нет.
	GetByCategory(ctx context.Context, category string) (Budget, error)
	// List возвращает все бюджеты; при отсутствии записей — пустой срез.
	List(ctx context.Context) ([]Budget, error)
}

// TransactionRepository описывает хранение расходов.
// Проверка бюджетного лимита относится к бизнес-логике, а не к этому контракту.
type TransactionRepository interface {
	// Add сохраняет расход и возвращает запись с присвоенным ID.
	Add(ctx context.Context, transaction Transaction) (Transaction, error)
	// List возвращает все расходы; при отсутствии записей — пустой срез.
	List(ctx context.Context) ([]Transaction, error)
	// SumByCategory возвращает сумму всех расходов категории, без расходов — 0.
	SumByCategory(ctx context.Context, category string) (float64, error)
}

// UnitOfWork выполняет callback с репозиториями в одной транзакции.
// Чтение бюджета через GetByCategory защищает его от параллельных изменений
// до завершения callback. При ошибке изменения откатываются.
type UnitOfWork interface {
	WithinTransaction(ctx context.Context, fn func(BudgetRepository, TransactionRepository) error) error
}
