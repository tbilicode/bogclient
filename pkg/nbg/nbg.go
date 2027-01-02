// Package nbg provides official exchange rates of the National Bank of Georgia
package nbg

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/url"
	"time"

	"github.com/effective-security/porto/pkg/retriable"
	"github.com/pkg/errors"
)

const (
	// DefaultServer is the public API host, it does not require authentication
	DefaultServer = "https://nbg.gov.ge"

	ratesPath  = "/gw/api/ct/monetarypolicy/currencies/en/json/"
	dateFormat = "2006-01-02"
)

// Tbilisi is the time zone of the official rates, Georgia has no daylight saving
var Tbilisi = time.FixedZone("Asia/Tbilisi", 4*60*60)

// NowFunc is a function that returns the current time
var NowFunc = time.Now

// Rate is the official price of one unit of the currency in GEL
type Rate struct {
	// Date is the day the rate is in force
	Date     time.Time
	Currency string
	// Value is kept as published, without conversion to float
	Value json.Number
}

// Rates is a list of rates, sorted by date
type Rates []Rate

// Client fetches rates
type Client struct {
	httpClient *retriable.Client
}

// NewClient returns a client for the server
func NewClient(server string, timeout time.Duration) (*Client, error) {
	c, err := retriable.Default(server)
	if err != nil {
		return nil, errors.WithMessage(err, "failed to create client")
	}
	if timeout > 0 {
		c.WithTimeout(timeout)
	}
	return &Client{httpClient: c}, nil
}

type dayRates struct {
	Currencies []struct {
		Code      string      `json:"code"`
		Quantity  int         `json:"quantity"`
		Rate      json.Number `json:"rate"`
		ValidFrom time.Time   `json:"validFromDate"`
	} `json:"currencies"`
}

// Month returns rates for every calendar day of the month, up to today.
// On the days without a publication, such as Sunday and Monday,
// the last published rate stays in force.
func (c *Client) Month(ctx context.Context, month time.Time, currencies []string) (Rates, error) {
	now := NowFunc().In(Tbilisi)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	// for a future date the API returns the latest rate, and it is not official for that date
	if start.After(today) {
		return nil, errors.Errorf("no rates for the future month: %s", start.Format("2006-01"))
	}

	var res Rates
	for day := start; day.Month() == start.Month() && !day.After(today); day = day.AddDate(0, 0, 1) {
		list, err := c.day(ctx, day, currencies)
		if err != nil {
			return nil, err
		}
		res = append(res, list...)
	}
	return res, nil
}

func (c *Client) day(ctx context.Context, day time.Time, currencies []string) (Rates, error) {
	date := day.Format(dateFormat)
	query := url.Values{
		"currencies": currencies,
		"date":       {date},
	}

	var resp []dayRates
	_, _, err := c.httpClient.Get(ctx, ratesPath+"?"+query.Encode(), &resp)
	if err != nil {
		return nil, errors.WithMessagef(err, "failed to get rates for %s", date)
	}

	found := make(map[string]json.Number)
	for _, r := range resp {
		for _, cur := range r.Currencies {
			if cur.Quantity != 1 {
				return nil, errors.Errorf("%s %s: unsupported quantity: %d", date, cur.Code, cur.Quantity)
			}
			if cur.ValidFrom.After(day) {
				return nil, errors.Errorf("%s %s: unexpected rate, valid from %s", date, cur.Code, cur.ValidFrom.Format(dateFormat))
			}
			if v, err := cur.Rate.Float64(); err != nil || v <= 0 {
				return nil, errors.Errorf("%s %s: invalid rate: %q", date, cur.Code, cur.Rate)
			}
			found[cur.Code] = cur.Rate
		}
	}

	res := make(Rates, 0, len(currencies))
	for _, code := range currencies {
		rate, ok := found[code]
		if !ok {
			return nil, errors.Errorf("%s %s: rate not found", date, code)
		}
		res = append(res, Rate{Date: day, Currency: code, Value: rate})
	}
	return res, nil
}

// ToManager writes the columns of manager.io Batch Create for exchange rates.
// ExchangeRateIsInverse is omitted, as by default the rate is the price
// of the foreign currency in the base currency, same as published.
func (r Rates) ToManager(w io.Writer, comma rune) error {
	writer := csv.NewWriter(w)
	writer.Comma = comma
	_ = writer.Write([]string{"Date", "Currency", "ExchangeRateValue"})
	for _, rate := range r {
		_ = writer.Write([]string{rate.Date.Format(dateFormat), rate.Currency, rate.Value.String()})
	}
	writer.Flush()
	return writer.Error()
}
