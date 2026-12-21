# Import a statement or enter activity manually

In **Imports**, choose an account that supports activity and check its verified source. Select a bank, card or brokerage export and choose **Preview import**. You can keep the original column names and order. PennyOS suggests a mapping and checks the transactions without changing account activity.

## Try a bank export

Use **Sample records** and a separate, empty USD bank account for the [fictional bank export](examples/statement.csv).

1. Choose **Preview import**. The title is on line 1 and the column names are on line 2. The fields use semicolons. Choose **Everyday** under **Account in file**. The Savings deposit is left out.
2. Check the columns, the dates and the signs. The first transaction is a $43.27 outflow on April 21, 2026. The second is a $1,250.00 inflow on April 22. In **More fields**, choose **Memo** under **Append memo** to include the location or pay period.
3. Under **Classify statement labels**, assign Purchase to **Expense** and Payroll to **Income**. The sample should show Maple Grocer as negative and North Works as positive.
4. Choose **Save preview**, review the two new transactions, then **Apply import**. In **Activity**, include April 2026. Income less spending should be $1,206.73. Applying the same file and choices again should show two duplicates and leave those totals unchanged.

## Check the file and mapping

PennyOS reads one table of delimited text. Each transaction needs a date and an amount. Supply a description from one or two columns or set a fallback. Use up to 256 columns, 500 transactions per selected range and 512 KiB of UTF-8 text per file. Split a larger file at a transaction boundary. Export a spreadsheet as text first.

- **File options** lets you choose an encoding if names look wrong. The browser detects UTF-8 and byte-order-marked UTF-16 and falls back to Windows-1252. The API receives the decoded text.
- **File layout** lets you choose another separator, set double, single or no quotes, and select a line range. Commas, semicolons, tabs, pipes and Excel `sep=` hints are among the recognized layouts. The first line includes column names when present. Use **A transaction** for a headerless export. Line numbers count physical lines, including lines inside quoted fields. Use **Read columns again** after adjusting the layout. Check that titles and totals fall outside the range.
- **Transaction date** prefers a posted date when several dates are available. Choose the date order for ambiguous values such as `04/05/2026`. Year-first dates, common numeric separators, English month names and dated timestamps are supported. Timestamps keep the calendar day printed on the statement. For Excel serial days or Unix seconds or milliseconds, choose the corresponding option. Dates after today in UTC are rejected.
- **How amounts are shown** handles signed amounts, reversed card signs, separate debit and credit columns, or one amount with a direction label. Use the label inputs for codes such as `P` and `R`. Money out becomes negative. Leave the unused debit or credit blank or zero. Two nonzero sides on one row require correction.
- **Number format** distinguishes `1,234.56` from `1.234,56`. Select the decimal mark if a value like `1,234` has no other context. Grouping spaces, apostrophes, matching currency symbols, parentheses, trailing minus signs and CR or DR markers are accepted. Use **Amounts in cents** only for integer minor units. The same unit applies to sale basis. PennyOS never rounds extra precision or exchanges currencies.
- **More fields** includes currency, transaction classification, category, matching reference and cost basis. If a file has multiple accounts, map its account column and select one value per destination. Repeat for each remaining account. Verify the currency and destination before applying. Only selected rows and mapped values are saved.
- **Classify statement labels** maps the export's transaction types to the supported kinds below. A category such as Groceries is separate from the treatment as an expense. Unknown classifications stay unclassified by default and contribute nothing to income or spending. **Use the amount sign** treats positive amounts as income and negative amounts as expenses. Check transfers, refunds and payments before using that option.

### Transaction IDs and overlaps

Prefer a stable bank transaction ID. When no column is selected, PennyOS derives IDs from the normalized date, description, amount, currency, matching reference and occurrence number within the file. This keeps repeated identical purchases separate in a single statement. It also lets exact reimports match despite reordered rows or changed number formatting.

Without a bank ID, changed amounts or descriptions can look like new transactions. Two indistinguishable purchases split across separate exports can look like the same purchase. Review the decisions carefully when files overlap or the mapping changes. A transfer reference shared between accounts serves a different purpose from a transaction ID.

## PennyOS template

The [four-row template](examples/checking.csv) still opens a saved preview directly. To change its mapping, enable **Review columns even for the PennyOS template** in **File options**. When writing this template, keep the header and include commas for empty fields.

```csv
external_id,date,description,amount,currency,kind,category,reference,basis
pay-001,2026-04-01,Sample pay,5200.00,USD,income,Salary,,
rent-001,2026-04-02,Sample rent,-2300.00,USD,expense,Housing,,
shop-001,2026-04-03,"Sample groceries, Main Street",-150.50,USD,expense,Groceries,,
move-001,2026-04-04,Sample transfer,-500.00,USD,transfer,,sample-pair,
```

| Column | Meaning |
| --- | --- |
| external_id | A stable statement ID, unique within the source and account. Maximum 120 characters. Preserve it across exports. |
| date | Effective date in YYYY-MM-DD, through today in UTC. |
| description | A single line up to 240 characters. Quote descriptions containing commas. |
| amount | Signed decimal units. Use positive for inflow, negative for outflow, up to 16 whole and two fractional digits. Omit currency symbols and grouping marks. |
| currency | The account's three-letter currency. |
| kind | Use one of the values below. Use unclassified when uncertain. |
| category | Optional label, up to 80 characters. |
| reference | Optional shared identifier for both sides of a transfer, payment or owner movement. Maximum 120 characters. |
| basis | Optional total cost basis for a sale. Leave empty when unknown. |

Supported kinds are `income`, `expense`, `refund`, `transfer`, `card_payment`, `loan_payment`, `sale`, `buy`, `dividend`, `reinvestment`, `deposit`, `withdrawal`, `owner_contribution`, `owner_withdrawal`, `interest`, `distribution` and `unclassified`. A description cannot change workspace settings. Importing activity does not invent a closing balance. Record a dated balance or statement separately.

## Use the API

The paths below are relative to `/v1/workspaces/{workspaceId}/finance`. Keep the same data mode and selected views on each request. File contents, saved previews, original field values and classifications are private financial data. Protect the database and its backups accordingly.

1. Post a JSON object with `sourceId` and `csv` to `/accounts/{accountId}/imports/inspect`. The response includes the layout, suggested fields, account choices, source types and up to five samples with problems first. This step saves nothing. To check edits, send the file again with `format` and `mapping`. A supplied mapping replaces the suggestions. Positions start at 1. Zero or an omitted column leaves a field unmapped.
2. Post the same input to `/accounts/{accountId}/imports`. A preview persists the mapped rows, their original values, line numbers and decisions. It changes no activity. You can omit the inspection call for known layouts. The four-row template produces four inserts.
3. An **invalid** job blocks the whole file. Correct the listed lines and submit another preview. A broken quote can prevent parsing the rest of the file. Size and header failures apply to the entire file.
4. Confirm a **preview** by posting to `/imports/{importId}/apply`. All revisions and the **applied** status commit together. The processed count moves from zero to the number of accepted rows, including duplicates. There is no asynchronous worker to start.
5. After a timeout or restart read `/imports/{importId}` or the 50 most recent jobs from `/imports`. Retry a preview with the same ID. Replaying an applied job returns the recorded outcome. A **stale** preview means another apply or source change affected the decision. Preview the file again and review the changes.

The following `format` and `mapping` fields reproduce the sample bank export choices. Add the actual verified `sourceId` and the complete text of the [sample file](examples/statement.csv) as `csv`. See the [OpenAPI schema](../api/openapi.yaml) for all options.

```json
{
  "format": { "delimiter": ";", "firstLine": 2, "header": "present" },
  "mapping": {
    "account": 1, "accountValue": "Everyday",
    "date": 2, "dateOrder": "dmy", "description": 3,
    "debit": 4, "credit": 5, "decimalMark": ",",
    "category": 6, "memo": 7, "kind": 8,
    "kindRules": [
      { "value": "Purchase", "kind": "expense" },
      { "value": "Payroll", "kind": "income" }
    ]
  }
}
```

Matching uses workspace, canonical account, source and external ID. Identical normalized rows are duplicates. A changed row with the same key adds a source revision when explicitly applied. Review updates carefully because an older export can restore older source values. IDs repeated within one file are rejected. Distinct IDs remain separate even if the amount and date match. Repeating the four-row template on an unchanged account produces four duplicates.

## Manual entries and corrections

Manual activity uses `POST /accounts/{accountId}/transactions` with the same fields in JSON, using `externalId` for the stable key. Retry with the same key and payload. A changed manual submission under an existing key returns a conflict.

Use `GET /transactions/{entryId}` to inspect the applied source revisions. `PUT /transactions/{entryId}/classification` accepts a correction containing kind, category and reference. Changes to the source preserve this correction. Send `{"reset":true}` to restore the latest source classification.

## Verification

With a freshly migrated disposable database and the test URLs from the [API guide](../README.md), run `go test -count=1 -v ./internal/finance`. The PostgreSQL suite checks inspection without persistence, scoped account filtering, preserving mapped source values, generated IDs, an injected failure during the final status update, a clean retry, duplicate and overlapping files, preserved corrections and cross-workspace denial. It also exercises invalid dates, currencies, malformed rows, size limits and manual retries.
