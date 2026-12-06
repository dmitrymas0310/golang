package ledger

import "ledger/internal/domain"

// Validatable задаёт контракт проверки валидности данных структуры.
type Validatable = domain.Validatable

// CheckValid проверяет любой объект, реализующий Validatable.
func CheckValid(v Validatable) error {
	return domain.CheckValid(v)
}
