package account

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mitchellh/go-homedir"
	"github.com/tbilicode/bogclient/internal/cli"
	"github.com/tbilicode/bogclient/pkg/bogapi"
	"github.com/tbilicode/bogclient/pkg/translate"
	"github.com/tbilicode/bogclient/pkg/wise"
)

type Cmd struct {
	Statement StatementCmd `cmd:"" help:"create statement"`
	Balance   BalanceCmd   `cmd:"" help:"prints account balance"`
	Translate TranslateCmd `cmd:"" help:"translate statement to English, requires GOOGLE API KEY"`
	Convert   ConvertCmd   `cmd:"" help:"convert statement to CSV or Excel"`
}

// BalanceCmd prints account balance
type BalanceCmd struct {
}

func (cmd *BalanceCmd) Run(ctx *cli.Cli) error {
	client, err := ctx.Client()
	if err != nil {
		return err
	}

	res, err := client.AllBalances(ctx.Context())
	if err != nil {
		return err
	}

	return ctx.Print(res)
}

// StatementCmd create statement
type StatementCmd struct {
	Account  string `help:"Filter by account, empty for all"`
	Currency string `help:"Filter by currency, empty for all"`
	Month    int    `help:"month to summarize, in 1-12 format"`
	From     string `help:"start date"`
	To       string `help:"end date"`
	Summary  bool   `help:"add summary"`
	Out      string `help:"output file, if not provided prints to stdout"`
}

func (cmd *StatementCmd) Run(ctx *cli.Cli) error {
	if cmd.Month == 0 && (cmd.From == "" || cmd.To == "") {
		return errors.New("either month or start and end dates must be provided")
	}
	if cmd.Month != 0 && (cmd.From != "" || cmd.To != "") {
		return errors.New("either month or start and end dates must be provided")
	}

	req := &bogapi.StatementRequest{
		StartDate: cmd.From,
		EndDate:   cmd.To,
		Account:   cmd.Account,
		Currency:  cmd.Currency,
		Summary:   cmd.Summary,
	}

	if cmd.Month != 0 {
		req.StartDate, req.EndDate = bogapi.MonthRange(cmd.Month)
	}

	client, err := ctx.Client()
	if err != nil {
		return err
	}

	res, err := client.AllStatements(ctx.Context(), req)
	if err != nil {
		return err
	}

	if cmd.Out != "" {
		return ctx.WriteFile(cmd.Out, res)
	}

	return ctx.Print(res)
}

type TranslateCmd struct {
	In       string `kong:"arg" help:"input file" required:""`
	Out      string `kong:"arg" help:"output file" required:""`
	APIKey   string `help:"API Key"`
	Provider string `help:"translation provider" enum:"google,ai" default:"google"`
}

func (cmd *TranslateCmd) Run(ctx *cli.Cli) error {
	data, err := os.ReadFile(cmd.In)
	if err != nil {
		return err
	}

	tr := translate.NewTranslator().WithAPIKey(cmd.APIKey)

	dict := filepath.Join(ctx.Storage, "dict.json")
	dict, _ = homedir.Expand(dict)

	err = tr.LoadDictionary(dict, true)
	if err != nil {
		return err
	}

	doc := new(bogapi.AccountStatements)
	err = json.Unmarshal(data, doc)
	if err != nil {
		return err
	}

	texts, err := tr.Extract(doc)
	if err != nil {
		return err
	}

	if len(texts) > 0 {
		err = tr.Translate(ctx.Context(), cmd.Provider, texts)
		if err != nil {
			return err
		}

		_ = tr.SaveDictionary(dict)

		replaced, err := tr.Update(ctx.Context(), doc)
		if err != nil {
			return err
		}
		fmt.Printf("Replaced %d items:\n\n", len(replaced))
		ctx.Print(replaced)
	} else {
		fmt.Fprintln(ctx.Writer(), "Nothing to translate")
	}

	data, err = json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}

	err = os.WriteFile(cmd.Out, []byte(data), 0644)
	if err != nil {
		return err
	}

	return nil
}

type ConvertCmd struct {
	Transactions ConvertTransactionsCmd `cmd:"" help:"convert transactions to CSV or Excel"`
	Daily        ConvertDailyCmd        `cmd:"" help:"convert daily summaries to CSV or Excel"`
	Global       ConvertGlobalCmd       `cmd:"" help:"convert global summaries to CSV or Excel"`
	Manager      ConvertManagerCmd      `cmd:"" help:"convert to manager.io bank statements, a file per account and currency"`
	Wise         ConvertWiseCmd         `cmd:"" help:"convert Wise CSV statement to manager.io CSV"`
}

type ConvertGlobalCmd struct {
	In     string `kong:"arg" help:"input file" required:""`
	Out    string `kong:"arg" help:"output file" required:""`
	Format string `help:"output format" enum:"csv,excel" default:"csv"`
}

func (cmd *ConvertGlobalCmd) Run(ctx *cli.Cli) error {
	data, err := os.ReadFile(cmd.In)
	if err != nil {
		return err
	}

	doc := new(bogapi.AccountStatements)
	err = json.Unmarshal(data, doc)
	if err != nil {
		return err
	}

	report := doc.GlobalSummaries()
	f, err := os.Create(cmd.Out)
	if err != nil {
		return err
	}
	defer f.Close()

	switch cmd.Format {
	case "csv":
		return report.ToCSV(f)
	case "excel", "xlsx":
		return report.ToExcel(f)
	default:
		return errors.New("unsupported format")
	}
}

type ConvertDailyCmd struct {
	In     string `kong:"arg" help:"input file" required:""`
	Out    string `kong:"arg" help:"output file" required:""`
	Format string `help:"output format" enum:"csv,excel" default:"csv"`
}

func (cmd *ConvertDailyCmd) Run(ctx *cli.Cli) error {
	data, err := os.ReadFile(cmd.In)
	if err != nil {
		return err
	}

	doc := new(bogapi.AccountStatements)
	err = json.Unmarshal(data, doc)
	if err != nil {
		return err
	}

	report := doc.Daily()
	f, err := os.Create(cmd.Out)
	if err != nil {
		return err
	}
	defer f.Close()

	switch cmd.Format {
	case "csv":
		return report.ToCSV(f)
	case "excel", "xlsx":
		return report.ToExcel(f)
	default:
		return errors.New("unsupported format")
	}
}

type ConvertTransactionsCmd struct {
	In     string `kong:"arg" help:"input file" required:""`
	Out    string `kong:"arg" help:"output file" required:""`
	Format string `help:"output format" enum:"csv,excel" default:"csv"`
	Dedup  bool   `help:"deduplicate transactions"`
}

func (cmd *ConvertTransactionsCmd) Run(ctx *cli.Cli) error {
	data, err := os.ReadFile(cmd.In)
	if err != nil {
		return err
	}

	doc := new(bogapi.AccountStatements)
	err = json.Unmarshal(data, doc)
	if err != nil {
		return err
	}

	report := doc.TransactionsReport()
	if cmd.Dedup {
		report = report.Dedup()
	}

	f, err := os.Create(cmd.Out)
	if err != nil {
		return err
	}
	defer f.Close()

	switch cmd.Format {
	case "csv":
		return report.ToCSV(f)
	case "excel", "xlsx":
		return report.ToExcel(f)
	default:
		return errors.New("unsupported format")
	}
}

// ConvertManagerCmd creates bank statements for manager.io
type ConvertManagerCmd struct {
	In     string `kong:"arg" help:"input file" required:""`
	OutDir string `kong:"arg" help:"output folder, created if it does not exist" required:""`
	Format string `help:"output format" enum:"csv,mt940" default:"csv"`
}

func (cmd *ConvertManagerCmd) Run(ctx *cli.Cli) error {
	data, err := os.ReadFile(cmd.In)
	if err != nil {
		return err
	}

	doc := new(bogapi.AccountStatements)
	err = json.Unmarshal(data, doc)
	if err != nil {
		return err
	}

	// reconciles all accounts before any file is written
	statements, err := doc.ManagerStatements()
	if err != nil {
		return err
	}

	err = os.MkdirAll(cmd.OutDir, 0755)
	if err != nil {
		return err
	}

	untranslated := 0
	for _, st := range statements {
		if len(st.Transactions) == 0 {
			fmt.Fprintf(ctx.Writer(), "%s %s: no transactions, skipped\n", st.Account, st.Currency)
			continue
		}
		for _, tx := range st.Transactions {
			if translate.IsGeorgian(tx.Payee) || translate.IsGeorgian(tx.Description) {
				untranslated++
			}
		}

		var buf bytes.Buffer
		ext := ".csv"
		if cmd.Format == "mt940" {
			ext = ".940"
			err = st.ToMT940(&buf)
		} else {
			err = st.ToCSV(&buf)
		}
		if err != nil {
			return err
		}

		file := filepath.Join(cmd.OutDir, st.FileName()+ext)
		err = os.WriteFile(file, buf.Bytes(), 0644)
		if err != nil {
			return err
		}

		balance := "balance not checked, no summary"
		if st.HasBalances {
			balance = fmt.Sprintf("balance %.2f -> %.2f", st.OpeningBalance, st.ClosingBalance)
		}
		fmt.Fprintf(ctx.Writer(), "%s: %d transactions, %s\n", file, len(st.Transactions), balance)
	}

	if untranslated > 0 {
		fmt.Fprintf(ctx.ErrWriter(), "WARNING: %d transactions have Georgian text, run `bog account translate` first\n", untranslated)
	}
	return nil
}

// ConvertWiseCmd converts a statement exported from Wise to manager.io
type ConvertWiseCmd struct {
	In  string `kong:"arg" help:"CSV statement exported from Wise" required:""`
	Out string `kong:"arg" help:"output file" required:""`
}

func (cmd *ConvertWiseCmd) Run(ctx *cli.Cli) error {
	data, err := os.ReadFile(cmd.In)
	if err != nil {
		return err
	}

	st, err := wise.ParseCSV(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if len(st.Transactions) == 0 {
		fmt.Fprintln(ctx.Writer(), "No transactions, skipped")
		return nil
	}

	var buf bytes.Buffer
	err = st.ToCSV(&buf)
	if err != nil {
		return err
	}

	err = os.WriteFile(cmd.Out, buf.Bytes(), 0644)
	if err != nil {
		return err
	}

	fmt.Fprintf(ctx.Writer(), "%s: %d transactions, %s balance %.2f -> %.2f\n",
		cmd.Out, len(st.Transactions), st.Currency, st.OpeningBalance, st.ClosingBalance)
	return nil
}
