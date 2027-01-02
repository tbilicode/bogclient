package nbg

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const ratesJSON = `[{"currencies":[
{"code":"EUR","quantity":1,"rate":2.7377,"validFromDate":"%[1]sT00:00:00.000Z"},
{"code":"USD","quantity":1,"rate":2.5870,"validFromDate":"%[1]sT00:00:00.000Z"}]}]`

func testClient(t *testing.T, now string, body func(date string) string) *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, ratesPath, r.URL.Path)
		assert.Equal(t, []string{"USD", "EUR"}, r.URL.Query()["currencies"])
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body(r.URL.Query().Get("date")))
	}))
	t.Cleanup(srv.Close)

	ts, err := time.Parse(time.RFC3339, now)
	require.NoError(t, err)
	NowFunc = func() time.Time { return ts }
	t.Cleanup(func() { NowFunc = time.Now })

	c, err := NewClient(srv.URL, 5*time.Second)
	require.NoError(t, err)
	return c
}

func TestMonth(t *testing.T) {
	published := func(date string) string { return fmt.Sprintf(ratesJSON, date) }
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	currencies := []string{"USD", "EUR"}

	t.Run("full month", func(t *testing.T) {
		c := testClient(t, "2027-01-15T00:00:00Z", published)
		rates, err := c.Month(context.Background(), dec, currencies)
		require.NoError(t, err)
		require.Len(t, rates, 62)
		assert.Equal(t, "2026-12-31", rates[61].Date.Format(dateFormat))
	})

	t.Run("up to today in Tbilisi", func(t *testing.T) {
		c := testClient(t, "2026-12-01T21:00:00Z", published)
		rates, err := c.Month(context.Background(), dec, currencies)
		require.NoError(t, err)

		var buf bytes.Buffer
		require.NoError(t, rates.ToManager(&buf, ','))
		assert.Equal(t, `Date,Currency,ExchangeRateValue
2026-12-01,USD,2.5870
2026-12-01,EUR,2.7377
2026-12-02,USD,2.5870
2026-12-02,EUR,2.7377
`, buf.String())

		buf.Reset()
		require.NoError(t, rates[:1].ToManager(&buf, '\t'))
		assert.Equal(t, "Date\tCurrency\tExchangeRateValue\n2026-12-01\tUSD\t2.5870\n", buf.String())
	})

	t.Run("future month", func(t *testing.T) {
		c := testClient(t, "2026-11-30T00:00:00Z", published)
		_, err := c.Month(context.Background(), dec, currencies)
		assert.ErrorContains(t, err, "future month: 2026-12")
	})

	for _, tc := range []struct{ name, body, err string }{
		{"empty", `[]`, "2026-12-01 USD: rate not found"},
		{"quantity", `[{"currencies":[{"code":"USD","quantity":100,"rate":1}]}]`, "unsupported quantity"},
		{"zero rate", `[{"currencies":[{"code":"USD","quantity":1,"rate":0}]}]`, "invalid rate"},
		{"later rate", fmt.Sprintf(ratesJSON, "2026-12-05"), "valid from 2026-12-05"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, "2027-01-15T00:00:00Z", func(string) string { return tc.body })
			_, err := c.Month(context.Background(), dec, currencies)
			assert.ErrorContains(t, err, tc.err)
		})
	}
}
