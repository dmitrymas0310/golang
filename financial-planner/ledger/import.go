package ledger

import (
	"ledger/internal/domain"
	"ledger/internal/service"
)

const (
	DefaultImportWorkers = service.DefaultImportWorkers
	MaxImportWorkers     = service.MaxImportWorkers
)

type BulkImportResult = domain.BulkImportResult
type BulkImportError = domain.BulkImportError
