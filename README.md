# bogclient

Bank of Georgia API client

## CLI

```sh
Usage: bog <command> [flags]

BOG client

Flags:
  -h, --help                                     Show context-sensitive help.
  -D, --debug                                    Enable debug mode
      --o="table"                                Print output format: json|yaml|table
      --cfg="~/.config/bogclient/config.yaml"    Configuration file
      --storage="~/.config/bogclient"            flag specifies to override default location: ~/.config/bogclient. Use BOG_STORAGE environment to override
      --timeout=6                                Connection timeout

Commands:
  account statement               create statement
  account balance                 prints account balance
  account translate               translate statement to English, requires GOOGLE API KEY
  account convert transactions    convert transactions to CSV or Excel
  account convert daily           convert daily summaries to CSV or Excel
  account convert global          convert global summaries to CSV or Excel
  account convert manager         convert to manager.io bank statements, a file per account and currency
  account convert wise            convert Wise CSV statement to manager.io CSV
  rates                           fetch official GEL rates for USD and EUR, for manager.io

Run "bog <command> --help" for more information on a command.
```

### manager.io

`account convert manager` creates a separate file per account and currency, as manager.io imports a statement into a single bank account.
Accounts without transactions are skipped.

```sh
bin/bog account convert manager /tmp/bog12-ai.eng.json /tmp/bog12-manager
```

- `--format csv` (default) has `Date, Payee, Reference, Description, Amount` columns.
- `--format mt940` creates `.940` files with opening and closing balances, and requires `--summary` in the statement. MT940 has no payee field, so the payee is only in the description.

With `--summary`, the command fails if the transactions do not add up to the closing balance.

Example flow:

```sh
bin/bog account statement --from 2026-12-01 --to 2026-12-31 --summary --out /tmp/bog12.json
bin/bog account convert daily /tmp/bog12.json /tmp/bog12-daily.xlsx --format excel
bin/bog account convert global /tmp/bog12.json /tmp/bog12-global.xlsx --format excel

bin/bog account translate /tmp/bog12.json /tmp/bog12-ai.eng.json --provider ai
bin/bog account convert transactions /tmp/bog12-ai.eng.json /tmp/bog12-ai.eng.xlsx --format excel

bin/bog account convert manager /tmp/bog12-ai.eng.json /tmp/bog12-manager --format csv
bin/bog account convert manager /tmp/bog12-ai.eng.json /tmp/bog12-manager --format mt940
```

To import a Wise statement, export it from Wise as CSV for one currency, and convert it to the same columns:

```sh
bin/bog account convert wise wise_USD_2026-12.csv wise_USD_2026-12-manager.csv
```

The command fails if the amounts do not add up to the running balance.

#### Exchange rates

`rates` fetches the official USD and EUR rates of the National Bank of Georgia, and does not need the BOG configuration:

```sh
bin/bog rates --month 2026-12 /tmp/rates-2026-12.csv
bin/bog rates --month 2026-12 /tmp/rates-2026-12.tsv --format tsv
```

The file has `Date, Currency, ExchangeRateValue` columns, and a rate for every calendar day.
On the days without a publication, the last published rate is in force. For the current month, rates are up to today.

To import, open Settings > Currencies > Exchange Rates > Batch Create in manager.io, and paste the rates with the header.
Manager.io reads only tab-separated text there: either open the CSV in a spreadsheet and copy the cells, or paste the content of the `tsv` file as is.
The base currency must be GEL, and the foreign currencies must have `USD` and `EUR` codes.
Batch Create adds new records, so importing the same month twice creates duplicates.
