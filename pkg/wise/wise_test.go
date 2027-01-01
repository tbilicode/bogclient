package wise

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	header = `"TransferWise ID",Date,"Date Time",Amount,Currency,Description,"Payment Reference","Running Balance","Exchange From","Exchange To","Exchange Rate","Payer Name","Payee Name","Payee Account Number",Merchant,"Card Last Four Digits","Card Holder Full Name",Attachment,Note,"Total fees","Exchange To Amount","Transaction Type","Transaction Details Type"` + "\n"

	card     = `CARD-3,31-12-2026,"31-12-2026 09:00:00.000",-10.10,USD,"Card transaction of 10.10 USD",,1089.90,,,,,,,"Shop, Inc",1234,"Joe Dow",,lunch,0.00,,DEBIT,CARD` + "\n"
	deposit  = `TRANSFER-2,31-12-2026,"31-12-2026 08:00:00.000",1000.00,USD,"Received money from ACME INC with reference PAYROLL",PAYROLL,1100.00,,,,"ACME INC",,,,,,,,0.00,,CREDIT,DEPOSIT` + "\n"
	transfer = `TRANSFER-1,01-12-2026,"01-12-2026 17:00:00.000",-50.00,USD,"Sent money to Jane Roe","Salary after tax",100.00,,,,,"Jane Roe",123,,,,,,0.00,,DEBIT,TRANSFER` + "\n"
)

func TestParseCSV(t *testing.T) {
	t.Parallel()

	exp := `Date,Payee,Reference,Description,Amount
2026-12-01,Jane Roe,TRANSFER-1,Sent money to Jane Roe; Salary after tax,-50.00
2026-12-31,ACME INC,TRANSFER-2,Received money from ACME INC with reference PAYROLL,1000.00
2026-12-31,"Shop, Inc",CARD-3,Card transaction of 10.10 USD; lunch,-10.10
`
	for _, in := range []string{
		header + card + deposit + transfer,
		"\ufeff" + header + transfer + deposit + card,
	} {
		st, err := ParseCSV(strings.NewReader(in))
		require.NoError(t, err)
		assert.Equal(t, "USD", st.Currency)
		assert.InDelta(t, 150, st.OpeningBalance, 0.001)
		assert.InDelta(t, 1089.9, st.ClosingBalance, 0.001)

		var buf bytes.Buffer
		require.NoError(t, st.ToCSV(&buf))
		assert.Equal(t, exp, buf.String())
	}

	st, err := ParseCSV(strings.NewReader(header))
	require.NoError(t, err)
	assert.Empty(t, st.Transactions)
}

func TestParseCSV_Errors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ in, err string }{
		{"", "empty"},
		{"Date,Amount\n", `missing column: "TransferWise ID"`},
		{header + card + transfer, "CARD-3 does not reconcile"},
		{header + deposit + strings.Replace(transfer, "USD", "EUR", 1), "single currency"},
		{header + strings.Replace(deposit, "31-12-2026,", "12/31/2026,", 1), "invalid date"},
		{header + strings.Replace(deposit, "1000.00", "x", 1), "invalid amount"},
	} {
		_, err := ParseCSV(strings.NewReader(tc.in))
		assert.ErrorContains(t, err, tc.err)
	}
}
