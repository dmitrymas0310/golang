package domain

// BulkImportError сохраняет индекс исходного элемента (с нуля) и причину отказа.
// HTTP-слой преобразует Err в сообщение, сохраняя внутренние детали в сервисе.
type BulkImportError struct {
	Index int
	Err   error
}

// BulkImportResult учитывает только операции, для которых получен исход.
// Accepted — подтверждённые сохранения, Rejected — операции с ошибкой,
// включая прерванные контекстом. При отмене их сумма может быть меньше размера пакета.
// При полном завершении Accepted + Rejected равно размеру пакета,
// а len(Errors) равно Rejected. Ошибки упорядочены по Index.
type BulkImportResult struct {
	Accepted int
	Rejected int
	Errors   []BulkImportError
}
