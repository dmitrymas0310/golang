package service_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"ledger/internal/domain"
	"ledger/internal/service"
)

type budgetStub struct {
	upsert func(context.Context, domain.Budget) error
	get    func(context.Context, string) (domain.Budget, error)
	list   func(context.Context) ([]domain.Budget, error)
}

func (s budgetStub) Upsert(ctx context.Context, b domain.Budget) error { return s.upsert(ctx, b) }
func (s budgetStub) GetByCategory(ctx context.Context, c string) (domain.Budget, error) {
	return s.get(ctx, c)
}
func (s budgetStub) List(ctx context.Context) ([]domain.Budget, error) { return s.list(ctx) }

type transactionStub struct {
	add  func(context.Context, domain.Transaction) (domain.Transaction, error)
	list func(context.Context) ([]domain.Transaction, error)
	sum  func(context.Context, string) (float64, error)
}

func (s transactionStub) Add(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	return s.add(ctx, tx)
}
func (s transactionStub) List(ctx context.Context) ([]domain.Transaction, error) { return s.list(ctx) }
func (s transactionStub) SumByCategory(ctx context.Context, c string) (float64, error) {
	return s.sum(ctx, c)
}

type unitOfWorkStub func(context.Context, func(domain.BudgetRepository, domain.TransactionRepository) error) error

func (s unitOfWorkStub) WithinTransaction(ctx context.Context, fn func(domain.BudgetRepository, domain.TransactionRepository) error) error {
	return s(ctx, fn)
}

func TestAddTransaction(t *testing.T) {
	t.Parallel()
	storageErr := errors.New("storage failed")
	tests := []struct {
		name              string
		total, amount     float64
		limit             float64
		getErr, sumErr    error
		addErr, commitErr error
		wantErr           error
		wantCalls         []string
	}{
		{name: "within budget", total: 40, amount: 10, limit: 100, wantCalls: []string{"begin", "budget", "sum", "add", "commit"}},
		{name: "exact limit", total: 40, amount: 60, limit: 100, wantCalls: []string{"begin", "budget", "sum", "add", "commit"}},
		{name: "exceeded", total: 40, amount: 61, limit: 100, wantErr: domain.ErrBudgetExceeded, wantCalls: []string{"begin", "budget", "sum", "rollback"}},
		{name: "decimal exact limit", total: 0.1, amount: 0.2, limit: 0.3, wantCalls: []string{"begin", "budget", "sum", "add", "commit"}},
		{name: "fractional excess", total: 0.3, amount: 0.001, limit: 0.3, wantErr: domain.ErrBudgetExceeded, wantCalls: []string{"begin", "budget", "sum", "rollback"}},
		{name: "no budget", amount: 1000, getErr: fmt.Errorf("category: %w", domain.ErrBudgetNotFound), wantCalls: []string{"begin", "budget", "add", "commit"}},
		{name: "budget failure", amount: 1, getErr: storageErr, wantErr: storageErr, wantCalls: []string{"begin", "budget", "rollback"}},
		{name: "sum failure", amount: 1, limit: 100, sumErr: storageErr, wantErr: storageErr, wantCalls: []string{"begin", "budget", "sum", "rollback"}},
		{name: "insert failure", amount: 1, limit: 100, addErr: storageErr, wantErr: storageErr, wantCalls: []string{"begin", "budget", "sum", "add", "rollback"}},
		{name: "commit failure", amount: 1, limit: 100, commitErr: storageErr, wantErr: storageErr, wantCalls: []string{"begin", "budget", "sum", "add", "commit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			input := domain.Transaction{Amount: tt.amount, Category: "Food", Description: "lunch", Date: "2026-11-02"}
			saved := input
			saved.ID = 42
			var calls []string
			checkContext := func(got context.Context) {
				t.Helper()
				if got != ctx {
					t.Fatal("request context was not forwarded")
				}
			}
			budgets := budgetStub{get: func(got context.Context, category string) (domain.Budget, error) {
				checkContext(got)
				if category != input.Category {
					t.Fatalf("budget category = %q", category)
				}
				calls = append(calls, "budget")
				return domain.Budget{Category: category, Limit: tt.limit}, tt.getErr
			}}
			expenses := transactionStub{
				sum: func(got context.Context, category string) (float64, error) {
					checkContext(got)
					if category != input.Category {
						t.Fatalf("sum category = %q", category)
					}
					calls = append(calls, "sum")
					return tt.total, tt.sumErr
				},
				add: func(got context.Context, transaction domain.Transaction) (domain.Transaction, error) {
					checkContext(got)
					if transaction != input {
						t.Fatalf("insert input = %v, want %v", transaction, input)
					}
					calls = append(calls, "add")
					return saved, tt.addErr
				},
			}
			unitOfWork := unitOfWorkStub(func(got context.Context, fn func(domain.BudgetRepository, domain.TransactionRepository) error) error {
				checkContext(got)
				calls = append(calls, "begin")
				if err := fn(budgets, expenses); err != nil {
					calls = append(calls, "rollback")
					return err
				}
				calls = append(calls, "commit")
				return tt.commitErr
			})
			// Пустые базовые репозитории: сценарий обязан использовать те,
			// которые предоставлены транзакцией, а не внешние подключения.
			application := service.New(budgetStub{}, transactionStub{}, unitOfWork)
			got, err := application.AddTransaction(ctx, input)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				saved = domain.Transaction{}
			}
			if got != saved {
				t.Fatalf("result = %v, want %v", got, saved)
			}
			if !reflect.DeepEqual(calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", calls, tt.wantCalls)
			}
		})
	}
}

func TestInvalidInputDoesNotAccessRepositories(t *testing.T) {
	t.Parallel()
	application := service.New(budgetStub{}, transactionStub{}, nil)
	for _, transaction := range []domain.Transaction{
		{Amount: 0, Category: "Food", Date: "2026-11-02"},
		{Amount: -1, Category: "Food", Date: "2026-11-02"},
		{Amount: math.NaN(), Category: "Food", Date: "2026-11-02"},
		{Amount: math.Inf(1), Category: "Food", Date: "2026-11-02"},
		{Amount: 1, Category: " ", Date: "2026-11-02"},
		{Amount: 1, Category: "Food", Date: "2026-02-30"},
	} {
		got, err := application.AddTransaction(context.Background(), transaction)
		if !errors.Is(err, service.ErrValidation) || got != (domain.Transaction{}) {
			t.Fatalf("invalid transaction result = %v, error = %v", got, err)
		}
		var validation *service.ValidationError
		if !errors.As(err, &validation) || errors.Unwrap(validation) == nil || err.Error() != transaction.Validate().Error() {
			t.Fatalf("validation error lost its cause or message: %v", err)
		}
	}
	for _, budget := range []domain.Budget{
		{Category: "Food", Limit: 0},
		{Category: "Food", Limit: -1},
		{Category: "Food", Limit: math.NaN()},
		{Category: "Food", Limit: math.Inf(1)},
		{Category: " ", Limit: 100},
	} {
		if err := application.SetBudget(context.Background(), budget); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("invalid budget error = %v", err)
		}
	}
}

func TestBudgetAndListOperations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wantBudgets := []domain.Budget{{Category: "Food", Limit: 100, Period: "month"}}
	wantTransactions := []domain.Transaction{{ID: 1, Category: "Food", Amount: 10, Date: "2026-11-02"}}
	storageErr := errors.New("storage failed")
	for _, repositoryErr := range []error{nil, storageErr} {
		var upsertCalled bool
		budgets := budgetStub{
			upsert: func(got context.Context, budget domain.Budget) error {
				upsertCalled = true
				if got != ctx || budget != wantBudgets[0] {
					t.Fatalf("upsert received unexpected input: %v", budget)
				}
				return repositoryErr
			},
			list: func(got context.Context) ([]domain.Budget, error) {
				if got != ctx {
					t.Fatal("budget list context was not forwarded")
				}
				return wantBudgets, repositoryErr
			},
		}
		expenses := transactionStub{list: func(got context.Context) ([]domain.Transaction, error) {
			if got != ctx {
				t.Fatal("expense list context was not forwarded")
			}
			return wantTransactions, repositoryErr
		}}
		application := service.New(budgets, expenses, nil)
		if err := application.SetBudget(ctx, wantBudgets[0]); !errors.Is(err, repositoryErr) || !upsertCalled {
			t.Fatalf("set budget error = %v, upsert called = %t", err, upsertCalled)
		}
		if got, err := application.ListBudgets(ctx); !errors.Is(err, repositoryErr) || !reflect.DeepEqual(got, wantBudgets) {
			t.Fatalf("budgets = %v, error = %v", got, err)
		}
		if got, err := application.ListTransactions(ctx); !errors.Is(err, repositoryErr) || !reflect.DeepEqual(got, wantTransactions) {
			t.Fatalf("transactions = %v, error = %v", got, err)
		}
	}
}

func TestCanceledContextDoesNotAccessRepositories(t *testing.T) {
	t.Parallel()
	application := service.New(budgetStub{}, transactionStub{}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := application.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 100}); !errors.Is(err, context.Canceled) {
		t.Fatalf("set budget error = %v", err)
	}
	if _, err := application.ListBudgets(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("list budgets error = %v", err)
	}
	if _, err := application.ListTransactions(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("list transactions error = %v", err)
	}
	if _, err := application.AddTransaction(ctx, domain.Transaction{Amount: 1, Category: "Food", Date: "2026-11-02"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("add transaction error = %v", err)
	}
}

func TestTransactionStartFailure(t *testing.T) {
	t.Parallel()
	wantErr := errors.New("cannot start transaction")
	unitOfWork := unitOfWorkStub(func(context.Context, func(domain.BudgetRepository, domain.TransactionRepository) error) error {
		return wantErr
	})
	application := service.New(budgetStub{}, transactionStub{}, unitOfWork)
	got, err := application.AddTransaction(context.Background(), domain.Transaction{Amount: 1, Category: "Food", Date: "2026-11-02"})
	if !errors.Is(err, wantErr) || got != (domain.Transaction{}) {
		t.Fatalf("result = %v, error = %v", got, err)
	}
}
