package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"ledger"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	application, closeFn, err := ledger.Open(ctx)
	cancel()
	if err != nil {
		log.Fatalf("Ledger startup failed: %v", err)
	}
	defer closeFn()
	log.Println("Ledger service initialized")

	queryCtx, queryCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer queryCancel()
	budgets, err := application.ListBudgets(queryCtx)
	if err != nil {
		log.Printf("Cannot list budgets: %v", err)
		return
	}
	transactions, err := application.ListTransactions(queryCtx)
	if err != nil {
		log.Printf("Cannot list transactions: %v", err)
		return
	}
	fmt.Println("Budgets:", budgets)
	fmt.Println("Transactions:", transactions)
}
