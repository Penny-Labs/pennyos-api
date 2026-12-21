# Import a statement or enter activity manually

Create an account that supports activity. Select the account and its verified activity source. Use the sample-data view and a USD bank account to try the [example CSV](examples/checking.csv). The example contains fictional transactions. Use a separate, empty sample account to check the counts below.

## Prepare the CSV

Save one account per UTF-8 CSV, with a header, up to 500 transactions and at most 512 KiB. A UTF-8 BOM, CRLF, and standard CSV quoting are accepted. Use this exact column order and include commas for empty fields. Convert other institution formats before importing.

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

## Preview, apply and recover

The paths below are relative to `/v1/workspaces/{workspaceId}/finance`. Keep the same data mode and selected views on each request. File contents, saved previews, original field values and classifications are private financial data. Protect the database and its backups accordingly.

1. Post `sourceId` and the text in `csv` to `/accounts/{accountId}/imports`. A preview persists the parsed rows, their original values, line numbers and decisions. It changes no activity. The example produces four inserts.
2. An **invalid** job blocks the whole file. Correct the listed lines and submit another preview. A broken quote can prevent parsing the rest of the file. Size and header failures apply to the entire file.
3. Confirm a **preview** by posting to `/imports/{importId}/apply`. All revisions and the **applied** status commit together. The processed count moves from zero to the number of accepted rows, including duplicates. There is no asynchronous worker to start.
4. After a timeout or restart read `/imports/{importId}` or the 50 most recent jobs from `/imports`. Retry a preview with the same ID. Replaying an applied job returns the recorded outcome. A **stale** preview means another apply or source change affected the decision. Preview the file again and review the changes.

Matching uses workspace, canonical account, source and external ID. Identical normalized rows are duplicates. A changed row with the same key adds a source revision when explicitly applied. Review updates carefully because an older export can restore older source values. IDs repeated within one file are rejected. Distinct IDs remain separate even if the amount and date match. Repeating the example on an unchanged account produces four duplicates.

Manual activity uses `POST /accounts/{accountId}/transactions` with the same fields in JSON, using `externalId` for the stable key. Retry with the same key and payload. A changed manual submission under an existing key returns a conflict.

Use `GET /transactions/{entryId}` to inspect the applied source revisions. `PUT /transactions/{entryId}/classification` accepts a correction containing kind, category and reference. Changes to the source preserve this correction. Send `{"reset":true}` to restore the latest source classification.

## Verification

With a freshly migrated disposable database and the test URLs from the [API guide](../README.md), run `go test -count=1 -v ./internal/finance`. The PostgreSQL suite checks an injected failure during the final status update, a clean retry, duplicate and overlapping files, preserved corrections and cross-workspace denial. It also exercises invalid dates, currencies, malformed rows, size limits and manual retries.
