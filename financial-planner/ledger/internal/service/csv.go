package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"ledger/internal/domain"
)

var ErrCSV = errors.New("invalid CSV")

type ParsedCSV struct {
	Transactions []domain.Transaction
	Indices      []int
	Errors       []domain.BulkImportError
}

// ParseCSV validates the full document before any inserts. Errors.Index is a
// zero-based data record index (the header is excluded).
func ParseCSV(ctx context.Context, text string) (ParsedCSV, error) {
	result := ParsedCSV{Errors: make([]domain.BulkImportError, 0)}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return result, fmt.Errorf("%w: missing header", ErrCSV)
	}
	columns := map[string]int{}
	for i, name := range header {
		if _, exists := columns[name]; exists {
			return result, fmt.Errorf("%w: duplicate column", ErrCSV)
		}
		columns[name] = i
	}
	for _, name := range []string{"amount", "category", "description", "date"} {
		if _, ok := columns[name]; !ok {
			return result, fmt.Errorf("%w: required columns are amount,category,description,date", ErrCSV)
		}
	}
	for index := 0; ; index++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return result, fmt.Errorf("%w: cannot parse record %d", ErrCSV, index)
		}
		if len(row) != len(header) {
			result.Errors = append(result.Errors, domain.BulkImportError{Index: index, Err: &ValidationError{Cause: errors.New("CSV field count differs from header")}})
			continue
		}
		amount, err := strconv.ParseFloat(row[columns["amount"]], 64)
		if err != nil {
			result.Errors = append(result.Errors, domain.BulkImportError{Index: index, Err: &ValidationError{Cause: errors.New("CSV amount must be a number")}})
			continue
		}
		result.Transactions = append(result.Transactions, domain.Transaction{Amount: amount, Category: row[columns["category"]], Description: row[columns["description"]], Date: row[columns["date"]]})
		result.Indices = append(result.Indices, index)
	}
	return result, nil
}
func ExportCSV(ctx context.Context, transactions []domain.Transaction) ([]byte, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write([]string{"id", "amount", "category", "description", "date"}); err != nil {
		return nil, err
	}
	for _, tx := range transactions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := writer.Write([]string{strconv.Itoa(tx.ID), strconv.FormatFloat(tx.Amount, 'f', 2, 64), tx.Category, tx.Description, tx.Date}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}

type Importer interface {
	ImportTransactions(context.Context, []domain.Transaction, int) (domain.BulkImportResult, error)
}

func ImportCSV(ctx context.Context, application Importer, text string, workers int) (domain.BulkImportResult, error) {
	parsed, err := ParseCSV(ctx, text)
	if err != nil {
		return domain.BulkImportResult{}, err
	}
	if workers == 0 {
		workers = DefaultImportWorkers
	}
	result, err := application.ImportTransactions(ctx, parsed.Transactions, workers)
	for i := range result.Errors {
		result.Errors[i].Index = parsed.Indices[result.Errors[i].Index]
	}
	result.Rejected += len(parsed.Errors)
	result.Errors = append(result.Errors, parsed.Errors...)
	sort.Slice(result.Errors, func(i, j int) bool { return result.Errors[i].Index < result.Errors[j].Index })
	return result, err
}
