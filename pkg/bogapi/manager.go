package bogapi

import (
	"encoding/csv"
	"fmt"
	"html"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/pkg/errors"
)

const (
	// bankPayee is the payee for fees, where BOG either leaves the counterparty
	// empty or repeats the one from the payment that was charged
	bankPayee = "Bank of Georgia"

	dateFormat = "2006-01-02"

	// balanceTolerance absorbs float64 noise, it is below the smallest currency unit
	balanceTolerance = 0.005

	// MT940 limits of the :86: field
	mt940InfoLines     = 6
	mt940InfoLineWidth = 65
)

// ManagerTransaction is a bank transaction in the form
// that manager.io recognizes on a bank statement import
type ManagerTransaction struct {
	Date time.Time
	// Payee is the counterparty: merchant, sender or recipient
	Payee string
	// Reference is the BOG entry ID, unique per transaction
	Reference   string
	Description string
	// Amount is positive for money in, and negative for money out
	Amount float64
	// Fee is set for the bank's own charges
	Fee bool
}

// ManagerStatement is a statement of one account in one currency,
// as manager.io imports a file into a single bank account
type ManagerStatement struct {
	Account      string
	Currency     string
	StartDate    string
	EndDate      string
	StatementID  int
	Transactions []ManagerTransaction

	// HasBalances is set if the source statement was created with summary
	HasBalances    bool
	OpeningBalance float64
	ClosingBalance float64
}

// ManagerStatements returns a statement per account and currency.
// If the summary is present, transactions must reconcile with the balances.
func (r *AccountStatements) ManagerStatements() ([]*ManagerStatement, error) {
	var res []*ManagerStatement
	for _, st := range r.Combined {
		ms := &ManagerStatement{
			Account:     st.Account,
			Currency:    st.Currency,
			StartDate:   st.StartDate,
			EndDate:     st.EndDate,
			StatementID: st.StatementID,
		}

		records := append([]Record(nil), st.Records...)
		sort.SliceStable(records, func(i, j int) bool {
			di, dj := time.Time(records[i].EntryDate), time.Time(records[j].EntryDate)
			if di.Equal(dj) {
				return records[i].EntryID < records[j].EntryID
			}
			return di.Before(dj)
		})

		var net float64
		for i := range records {
			tx := managerTransaction(&records[i])
			net += tx.Amount
			ms.Transactions = append(ms.Transactions, tx)
		}

		if st.Summary != nil {
			ms.HasBalances = true
			ms.OpeningBalance = st.Summary.GlobalSummary.InAmount
			ms.ClosingBalance = st.Summary.GlobalSummary.OutAmount
			if math.Abs(ms.OpeningBalance+net-ms.ClosingBalance) > balanceTolerance {
				return nil, errors.Errorf(
					"%s %s does not reconcile: opening %.2f, transactions %.2f, closing %.2f",
					st.Account, st.Currency, ms.OpeningBalance, net, ms.ClosingBalance)
			}
		}
		res = append(res, ms)
	}
	return res, nil
}

// FileName returns the base file name without extension
func (s *ManagerStatement) FileName() string {
	return fmt.Sprintf("%s_%s_%s_%s", s.Account, s.Currency, s.StartDate, s.EndDate)
}

// ToCSV writes the columns recognized by manager.io
func (s *ManagerStatement) ToCSV(w io.Writer) error {
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"Date", "Payee", "Reference", "Description", "Amount"})
	for _, tx := range s.Transactions {
		_ = writer.Write([]string{
			tx.Date.Format(dateFormat),
			tx.Payee,
			tx.Reference,
			tx.Description,
			formatFloat(tx.Amount),
		})
	}
	writer.Flush()
	return writer.Error()
}

// ToMT940 writes SWIFT MT940 statement, it requires balances.
// The text is UTF-8 and is not reduced to the SWIFT character set.
func (s *ManagerStatement) ToMT940(w io.Writer) error {
	if !s.HasBalances {
		return errors.Errorf("%s %s has no balances, create the statement with --summary", s.Account, s.Currency)
	}
	start, err := time.Parse(dateFormat, s.StartDate)
	if err != nil {
		return errors.WithMessage(err, "invalid start date")
	}
	end, err := time.Parse(dateFormat, s.EndDate)
	if err != nil {
		return errors.WithMessage(err, "invalid end date")
	}

	lines := []string{
		fmt.Sprintf(":20:%d", s.StatementID),
		":25:" + s.Account,
		":28C:" + end.Format("0601") + "/1",
		":60F:" + s.mt940Balance(start, s.OpeningBalance),
	}
	for _, tx := range s.Transactions {
		code := "NMSC"
		if tx.Fee {
			code = "NCHG"
		}
		mark, amount := mt940Amount(tx.Amount)
		lines = append(lines, ":61:"+tx.Date.Format("060102")+mark+amount+code+tx.Reference)

		info := tx.Description
		if !strings.Contains(info, tx.Payee) {
			info = tx.Payee + " " + info
		}
		if wrapped := mt940Wrap(info); len(wrapped) > 0 {
			wrapped[0] = ":86:" + wrapped[0]
			lines = append(lines, wrapped...)
		}
	}
	lines = append(lines, ":62F:"+s.mt940Balance(end, s.ClosingBalance), "-")

	_, err = io.WriteString(w, strings.Join(lines, "\r\n")+"\r\n")
	return err
}

func (s *ManagerStatement) mt940Balance(date time.Time, balance float64) string {
	mark, amount := mt940Amount(balance)
	return mark + date.Format("060102") + s.Currency + amount
}

// mt940Amount returns the credit or debit mark, and the amount with decimal comma
func mt940Amount(f float64) (string, string) {
	mark := "C"
	if f < 0 {
		mark = "D"
	}
	return mark, strings.Replace(formatFloat(math.Abs(f)), ".", ",", 1)
}

// mt940Wrap splits the text by words, and truncates it to the limits of :86: field
func mt940Wrap(text string) []string {
	var lines []string
	line := ""
	flush := func() {
		if line != "" {
			lines = append(lines, line)
			line = ""
		}
	}
	for _, word := range strings.Fields(text) {
		if line == "" {
			// on a new line these start a field, or end the message
			word = strings.TrimLeft(word, ":-")
		}
		if line != "" && len([]rune(line))+1+len([]rune(word)) > mt940InfoLineWidth {
			flush()
			word = strings.TrimLeft(word, ":-")
		}
		for r := []rune(word); len(r) > mt940InfoLineWidth; r = []rune(word) {
			lines = append(lines, string(r[:mt940InfoLineWidth]))
			word = strings.TrimLeft(string(r[mt940InfoLineWidth:]), ":-")
		}
		if line != "" && word != "" {
			line += " "
		}
		line += word
	}
	flush()
	if len(lines) > mt940InfoLines {
		lines = lines[:mt940InfoLines]
	}
	return lines
}

func managerTransaction(r *Record) ManagerTransaction {
	fee := r.DocumentProductGroup == "COM" || r.DocumentProductGroup == "FEE"

	description := r.EntryComment
	if strings.TrimSpace(description) == "" {
		description = r.DocumentNomination
	}
	if r.DocumentProductGroup == "PMI" {
		// SWIFT line breaks
		description = strings.ReplaceAll(description, `\`, "")
	}

	payee := bankPayee
	if !fee {
		payee = managerPayee(r)
	}

	return ManagerTransaction{
		Date:        time.Time(r.EntryDate),
		Payee:       payee,
		Reference:   formatUInt(uint64(r.EntryID)),
		Description: cleanText(description),
		Amount:      r.EntryAmountCredit - r.EntryAmountDebit,
		Fee:         fee,
	}
}

func managerPayee(r *Record) string {
	if merchant := cardMerchant(r.DocumentNomination); merchant != "" {
		return merchant
	}
	sender, beneficiary := partyName(r.SenderDetails.Name), partyName(r.BeneficiaryDetails.Name)
	if sender == beneficiary {
		// transfer or conversion between own accounts
		return ""
	}
	if r.EntryAmountCredit > 0 {
		return sender
	}
	return beneficiary
}

// cardMerchant returns the merchant from a card payment:
//
//	Payment - amount: USD 4; MCC: 7372; merchant name: GITHUB, INC.; authorization date: ...
//
// The labels depend on the translation, so the merchant is found by its position after MCC.
func cardMerchant(nomination string) string {
	parts := strings.Split(nomination, ";")
	for i, part := range parts[:len(parts)-1] {
		if strings.HasPrefix(strings.TrimSpace(part), "MCC:") {
			_, merchant, _ := strings.Cut(parts[i+1], ":")
			return cleanText(merchant)
		}
	}
	return ""
}

// partyName removes the address from a SWIFT party, where lines are separated by a backslash:
//
//	1/ACME INC\2/1 MAIN STREET\3/US/NEW YORK
func partyName(name string) string {
	name = strings.ReplaceAll(name, `\//`, "") // continuation of the previous line
	name, _, _ = strings.Cut(name, `\`)
	return cleanText(strings.TrimPrefix(name, "1/"))
}

// cleanText unescapes HTML entities returned by BOG, and collapses whitespace
func cleanText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}
