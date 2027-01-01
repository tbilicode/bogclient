// Package wise reads statements exported from Wise
package wise

import (
	"bytes"
	"encoding/csv"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/tbilicode/bogclient/pkg/bogapi"
)

const (
	colID          = "TransferWise ID"
	colDate        = "Date"
	colAmount      = "Amount"
	colCurrency    = "Currency"
	colDescription = "Description"
	colReference   = "Payment Reference"
	colBalance     = "Running Balance"
	colPayer       = "Payer Name"
	colPayee       = "Payee Name"
	colMerchant    = "Merchant"
	colNote        = "Note"

	dateFormat = "02-01-2006"

	// balanceTolerance absorbs float64 noise, it is below the smallest currency unit
	balanceTolerance = 0.005
)

// columns that must be present in the export
var columns = []string{
	colID, colDate, colAmount, colCurrency, colDescription, colReference,
	colBalance, colPayer, colPayee, colMerchant, colNote,
}

// ParseCSV reads a CSV statement of one Wise balance, and returns transactions from the oldest.
// It fails if the amounts do not add up to the running balance.
func ParseCSV(r io.Reader) (*bogapi.ManagerStatement, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.WithMessage(err, "failed to read file")
	}
	// Excel adds the byte order mark, and it breaks the quoted header
	data = bytes.TrimPrefix(data, []byte("\ufeff"))

	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		return nil, errors.WithMessage(err, "failed to read CSV")
	}
	if len(rows) == 0 {
		return nil, errors.New("the file is empty")
	}

	index := make(map[string]int)
	for i, name := range rows[0] {
		index[strings.TrimSpace(name)] = i
	}
	for _, name := range columns {
		if _, ok := index[name]; !ok {
			return nil, errors.Errorf("not a Wise statement, missing column: %q", name)
		}
	}

	res := new(bogapi.ManagerStatement)
	rows = rows[1:]
	if len(rows) == 0 {
		return res, nil
	}

	balances := make([]float64, 0, len(rows))
	for i, row := range rows {
		get := func(name string) string {
			return strings.Join(strings.Fields(row[index[name]]), " ")
		}

		currency := get(colCurrency)
		if i == 0 {
			res.Currency = currency
		} else if currency != res.Currency {
			return nil, errors.Errorf("transaction %s: expected a single currency %s, got %s", get(colID), res.Currency, currency)
		}
		date, err := time.Parse(dateFormat, get(colDate))
		if err != nil {
			return nil, errors.WithMessagef(err, "transaction %s: invalid date", get(colID))
		}
		amount, err := strconv.ParseFloat(get(colAmount), 64)
		if err != nil {
			return nil, errors.WithMessagef(err, "transaction %s: invalid amount", get(colID))
		}
		balance, err := strconv.ParseFloat(get(colBalance), 64)
		if err != nil {
			return nil, errors.WithMessagef(err, "transaction %s: invalid running balance", get(colID))
		}

		payee := get(colMerchant)
		if payee == "" {
			if amount > 0 {
				payee = get(colPayer)
			} else {
				payee = get(colPayee)
			}
		}

		// Wise includes the reference in the description only for some transactions
		description := get(colDescription)
		for _, extra := range []string{get(colReference), get(colNote)} {
			if extra != "" && !strings.Contains(description, extra) {
				description = strings.TrimPrefix(description+"; "+extra, "; ")
			}
		}

		balances = append(balances, balance)
		res.Transactions = append(res.Transactions, bogapi.ManagerTransaction{
			Date:        date,
			Payee:       payee,
			Reference:   get(colID),
			Description: description,
			Amount:      amount,
		})
	}

	// Wise exports the newest transactions first
	if findBalanceGap(res.Transactions, balances) >= 0 {
		slices.Reverse(res.Transactions)
		slices.Reverse(balances)
		if i := findBalanceGap(res.Transactions, balances); i >= 0 {
			return nil, errors.Errorf("transaction %s does not reconcile: previous balance %.2f, amount %.2f, balance %.2f",
				res.Transactions[i].Reference, balances[i-1], res.Transactions[i].Amount, balances[i])
		}
	}

	res.HasBalances = true
	res.OpeningBalance = balances[0] - res.Transactions[0].Amount
	res.ClosingBalance = balances[len(balances)-1]
	return res, nil
}

// findBalanceGap returns the index of the first transaction that does not add up
// to its running balance, or -1. Transactions are expected from the oldest.
func findBalanceGap(list []bogapi.ManagerTransaction, balances []float64) int {
	for i := 1; i < len(list); i++ {
		if math.Abs(balances[i-1]+list[i].Amount-balances[i]) > balanceTolerance {
			return i
		}
	}
	return -1
}
