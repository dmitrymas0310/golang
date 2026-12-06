package service

import (
	"errors"
	"math/big"
	"strconv"
)

// Сравниваем десятичные представления отдельно, до сложения float64.
// Так 0.1 + 0.2 не превышает лимит 0.3. Входящая сумма не округляется:
// как и раньше, правило применяется до округления NUMERIC при вставке.
func exceedsBudget(total, amount, limit float64) (bool, error) {
	values := [3]*big.Rat{}
	for i, value := range []float64{total, amount, limit} {
		decimal, ok := new(big.Rat).SetString(strconv.FormatFloat(value, 'f', -1, 64))
		if !ok {
			return false, errors.New("invalid monetary value in budget calculation")
		}
		values[i] = decimal
	}
	return new(big.Rat).Add(values[0], values[1]).Cmp(values[2]) > 0, nil
}
