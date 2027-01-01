package bogapi

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadStatements(t *testing.T, file string) *AccountStatements {
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	res := new(AccountStatements)
	require.NoError(t, json.Unmarshal(data, res))
	return res
}

func TestManagerCSV(t *testing.T) {
	t.Parallel()

	list, err := loadStatements(t, "../translate/testdata/statement_feb_eng.json").ManagerStatements()
	require.NoError(t, err)
	require.Len(t, list, 6)

	tcases := []struct {
		idx  int
		name string
		exp  string
	}{
		{0, "GE12BG0000000106360002_GEL_2025-02-01_2025-02-28", `Date,Payee,Reference,Description,Amount
2025-02-18,Bank of Georgia,91571879253,Card protection service fee 0002,50.00
2025-02-18,Bank of Georgia,91571879352,Card protection service fee 0002,-50.00
`},
		{2, "GE12BG0000000106360002_EUR_2025-02-01_2025-02-28", `Date,Payee,Reference,Description,Amount
2025-02-18,Joe Dow,91551377967,/PURP/BEXP///ROC/1226351243///URI/Account funding,500.00
2025-02-18,Bank of Georgia,91571879202,Card protection service fee 0002,-17.39
2025-02-19,,91600381646,Currency exchange operation. Rate: 2.893 Counter amount: GEL578.6. Conversion,-200.00
`},
		{3, "GE12BG0000000106360001_USD_2025-02-01_2025-02-28", "Date,Payee,Reference,Description,Amount\n"},
	}
	for _, tc := range tcases {
		assert.Equal(t, tc.name, list[tc.idx].FileName())
		var buf bytes.Buffer
		require.NoError(t, list[tc.idx].ToCSV(&buf))
		assert.Equal(t, tc.exp, buf.String())
	}

	// no summary in the source
	assert.ErrorContains(t, list[0].ToMT940(&bytes.Buffer{}), "--summary")
}

func TestManagerMT940(t *testing.T) {
	t.Parallel()

	doc := loadStatements(t, "../translate/testdata/statement_feb_eng.json")
	doc.Combined = doc.Combined[5:]
	st := doc.Combined[0]
	st.StatementID = 123
	st.Summary = &StatementSummary{GlobalSummary: GlobalSummary{InAmount: -100, OutAmount: 343.6}}

	list, err := doc.ManagerStatements()
	require.NoError(t, err)

	var buf bytes.Buffer
	require.NoError(t, list[0].ToMT940(&buf))
	assert.Equal(t, strings.Join([]string{
		":20:123",
		":25:GE12BG0000000106360001",
		":28C:2502/1",
		":60F:D250201GEL100,00",
		":61:250219C578,60NMSC91600381644",
		":86:Currency exchange transaction. Rate: 2.893 Counter amount:",
		"EUR200.. Conversion",
		":61:250222D135,00NMSC91740639823",
		":86:Payment - Amount: GEL 135; MCC: 4814; Merchant Name:",
		"salerequest.silknet.com; Authorization Date: 19/02/2025 16:06:42;",
		"Card Number: 42222*******0002; Authorization Code: 442775",
		":62F:C250228GEL343,60",
		"-",
		"",
	}, "\r\n"), buf.String())

	// a missing transaction must not be silently exported
	st.Records = st.Records[1:]
	_, err = doc.ManagerStatements()
	assert.ErrorContains(t, err, "does not reconcile")
}

func TestManagerPayee(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "UBER *TRIP", cardMerchant("გადახდა - თანხა: USD 5; MCC: 4121; მერჩანტის დასახელება: UBER   *TRIP; ავტორიზაციის თარიღი: 30/11/2026"))
	assert.Empty(t, cardMerchant("Salary; December"))
	assert.Empty(t, cardMerchant(""))

	assert.Equal(t, "ACME INC", partyName(`1/ACME INC\2/1 MAIN STREET, SU\//ITE 2\3/US/NEW YORK`))
	assert.Equal(t, "ACME HOLDING", partyName(`1/ACME HOL\//DING\2/1 MAIN STREET`))
	assert.Equal(t, "O'Neil LLC", partyName("O&apos;Neil LLC"))

	// commission repeats the beneficiary of the payment
	tx := managerTransaction(&Record{
		DocumentProductGroup: "COM",
		BeneficiaryDetails:   BeneficiaryDetails{Name: "Treasury"},
		EntryAmountDebit:     5,
	})
	assert.Equal(t, bankPayee, tx.Payee)
	assert.Equal(t, -5.0, tx.Amount)
}

func TestMT940Wrap(t *testing.T) {
	t.Parallel()

	assert.Empty(t, mt940Wrap(" "))
	long := strings.Repeat("a", 64)
	// a line must not start with a field tag or the end of message
	assert.Equal(t, []string{"x: " + long[:62], "61:b -"}, mt940Wrap("x: "+long[:62]+" :61:b -"))
	assert.Equal(t, []string{long + "a", "aa b"}, mt940Wrap(long+"aaa b"))
	assert.Len(t, mt940Wrap(strings.Repeat(long+" ", 10)), mt940InfoLines)
}
