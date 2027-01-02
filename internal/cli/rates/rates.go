package rates

import (
	"bytes"
	"fmt"
	"os"
	"time"

	"github.com/pkg/errors"
	"github.com/tbilicode/bogclient/internal/cli"
	"github.com/tbilicode/bogclient/pkg/nbg"
)

// Cmd fetches official GEL exchange rates for manager.io
type Cmd struct {
	Out    string `kong:"arg" help:"output file" required:""`
	Month  string `help:"month in YYYY-MM format" required:""`
	Format string `help:"output format, use tsv to paste into manager.io without a spreadsheet" enum:"csv,tsv" default:"csv"`
}

func (cmd *Cmd) Run(ctx *cli.Cli) error {
	month, err := time.Parse("2006-01", cmd.Month)
	if err != nil {
		return errors.Errorf("invalid month %q, expected YYYY-MM", cmd.Month)
	}

	client, err := nbg.NewClient(nbg.DefaultServer, time.Duration(ctx.Timeout)*time.Second)
	if err != nil {
		return err
	}
	rates, err := client.Month(ctx.Context(), month, []string{"USD", "EUR"})
	if err != nil {
		return err
	}

	comma := ','
	if cmd.Format == "tsv" {
		comma = '\t'
	}
	var buf bytes.Buffer
	err = rates.ToManager(&buf, comma)
	if err != nil {
		return err
	}
	err = os.WriteFile(cmd.Out, buf.Bytes(), 0644)
	if err != nil {
		return err
	}

	fmt.Fprintf(ctx.Writer(), "%s: %d rates, %s - %s\n", cmd.Out, len(rates),
		rates[0].Date.Format("2006-01-02"), rates[len(rates)-1].Date.Format("2006-01-02"))
	return nil
}
