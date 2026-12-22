# Import a statement or enter activity manually

In **Imports**, choose an account that supports activity and check its verified source. Select a bank, card or brokerage export and choose **Preview import**. You can keep the original column names and order. PennyOS suggests a mapping and checks the transactions without changing account activity.

## Try a bank export

Use **Sample records** and a separate, empty USD bank account for the [fictional bank export](examples/statement.csv).

1. Choose **Preview import**. The title is on line 1 and the column names are on line 2. The fields use semicolons. Choose **Everyday** under **Account in file**. The Savings deposit is left out.
2. Check the columns, the dates and the signs. The first transaction is a $43.27 outflow on April 21, 2026. The second is a $1,250.00 inflow on April 22. In **More fields**, choose **Memo** under **Append memo** to include the location or pay period.
3. Under **Classify statement labels**, assign Purchase to **Expense** and Payroll to **Income**. The sample should show Maple Grocer as negative and North Works as positive.
4. Choose **Save preview**, review the two new transactions, then **Apply import**. In **Activity**, include April 2026. Income less spending should be $1,206.73. Applying the same file and choices again should show two duplicates and leave those totals unchanged.

## Check the file and mapping

PennyOS reads one table of delimited text. Each transaction needs a date and an amount. Supply a description from one or two columns or set a fallback. Select the complete statement, regardless of its row count, column count or file size. The browser and API process large files in parts. Export a spreadsheet as text first.

- **File options** lets you choose an encoding if names look wrong. The browser detects UTF-8 and byte-order-marked UTF-16 and falls back to Windows-1252. The API receives the decoded text.
- **File layout** lets you choose another separator, set double, single or no quotes, and select a line range. Commas, semicolons, tabs, pipes and Excel `sep=` hints are among the recognized layouts. The first line includes column names when present. Use **A transaction** for a headerless export. Line numbers count physical lines, including lines inside quoted fields. Use **Read columns again** after adjusting the layout. Check that titles and totals fall outside the range.
- **Transaction date** prefers a posted date when several dates are available. Choose the date order for ambiguous values such as `04/05/2026`. Year-first dates, common numeric separators, English month names and dated timestamps are supported. Timestamps keep the calendar day printed on the statement. For Excel serial days or Unix seconds or milliseconds, choose the corresponding option. Dates after today in UTC are rejected.
- **How amounts are shown** handles signed amounts, reversed card signs, separate debit and credit columns, or one amount with a direction label. Use the label inputs for codes such as `P` and `R`. Money out becomes negative. Leave the unused debit or credit blank or zero. Two nonzero sides on one row require correction.
- **Number format** distinguishes `1,234.56` from `1.234,56`. Select the decimal mark if a value like `1,234` has no other context. Grouping spaces, apostrophes, matching currency symbols, parentheses, trailing minus signs and CR or DR markers are accepted. Use **Amounts in cents** only for integer minor units. The same unit applies to sale basis. PennyOS never rounds extra precision or exchanges currencies.
- **More fields** includes currency, transaction classification, category, matching reference and cost basis. If a file has multiple accounts, map its account column and select one value per destination. Repeat for each remaining account. Verify the currency and destination before applying. Only selected rows and mapped values are saved.
- **Classify statement labels** maps the export's transaction types to the supported kinds below. A category such as Groceries is separate from the treatment as an expense. Unknown classifications stay unclassified by default and contribute nothing to income or spending. **Use the amount sign** treats positive amounts as income and negative amounts as expenses. Check transfers, refunds and payments before using that option.

### Large statements

Choose the original export once. The browser reads it in 128 KiB slices, preserves characters across boundaries and waits for each upload acknowledgement. **Cancel** stops the transfer. A file with multiple accounts still needs one preview per destination. The date and decimal choices use evidence across the selected transactions, including the last row.

The API temporarily stages large uploads in the selected workspace. It reuses the same file when you edit a mapping. Choosing **Change file or account** discards the draft. Saving a preview removes the draft and keeps only the mapped values and decisions for the selected transactions. An interrupted draft expires after one hour of inactivity. If it expires, upload the file again. A saved preview survives a restart.

The sample shows up to five rows, with errors first. Expand the error list to review more. The saved preview shows 20 decisions per page. Use **Last** to check the end. **Apply import** commits all pages together. A problem on any line blocks the entire import.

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

1. Post a JSON object with `sourceId` and either `csv` or a completed `uploadId` to `/accounts/{accountId}/imports/inspect`. The response includes the layout, suggested fields, account choices, source types and up to five samples with problems first. Inspection creates no job or activity. To check edits, send the same input with `format` and `mapping`. Read further pages of 100 errors using `?issueOffset=100`, then `?issueOffset=200` and so on. The total error count stays in `failed`. A supplied mapping replaces the suggestions. Positions start at 1. Zero or an omitted column leaves a field unmapped.
2. Post the same input to `/accounts/{accountId}/imports`. A preview persists the mapped rows, their original values, line numbers and decisions. It changes no activity. You can omit the inspection call for known layouts. The four-row template produces four inserts.
3. An **invalid** job blocks the whole file. Correct the listed lines and submit another preview. A broken quote can prevent parsing the rest of the file. Review the file layout when header or separator detection fails.
4. Confirm a **preview** by posting to `/imports/{importId}/apply?version=N` with the latest `reviewVersion` as `N`. All revisions and the **applied** status commit together. The processed count moves from zero to the number of accepted rows, including duplicates. There is no asynchronous worker to start.
5. After a timeout or restart read `/imports/{importId}` or browse `GET /imports`. The list defaults to the 50 newest jobs in the selected views. Use `?limit=10&offset=50` for the next ten. The list accepts 1 to 50 jobs per page. Retry a preview with the same ID. Replaying an applied job returns the recorded outcome. A **stale** preview means another apply or source change affected the decision. Preview the file again and review the changes.

### Save column choices for the next statement

Use `GET /accounts/{accountId}/imports/mappings?sourceId={sourceId}` to list the saved names, keys, mappings and collection version. The list belongs to this account's activity source, data mode, workspace and selection of views. Use the same URL for a POST. Send the current `version`, a `name`, the action `save` or `replace`, and the inspection input under `statement` with the chosen mapping. The server checks the file again. Saving a mapping leaves a temporary upload available for the preview and adds no transactions. With action `remove`, omit `statement`.

Compare the saved `columnKey` with the inspection result before offering reuse. The key includes the header setting and ordered labels, trimmed and compared without case. Without a header, a matching width is only a hint. Check the layout, dates, signs and sample values every time. The mapping excludes example rows and the selected account value from a multi-account file. Select that value again before previewing.

### Page through decisions

The preview, detail and apply responses accept `offset` and `limit` for row decisions. The default and largest page size is 500. Keep reading until the number of reviewed decisions reaches `counts.total`. For example, `GET /imports/{importId}?offset=500&limit=20` returns the next 20 decisions. The detail endpoint lists errors first. Preview creation and apply return file order. Pagination never changes the rows processed by an apply.

### Review and discard a preview

Use `GET /imports/{importId}?filter=unclassified&limit=20` to find rows without a classification. Use `uncategorized` for blank categories or `duplicates` for repeated rows. On a filtered page, `filteredTotal` is the number of matches. Each row has an absolute `position` for editing. In an unfiltered preview, add the row's zero-based index to `rowOffset`. The physical line number can differ from the position because of headers, quoted newlines and account filtering.

Use `PUT /imports/{importId}/classification?version=N` with the position, line and classification. For example, a transaction on the first line after a header might have this correction.

```json
{
  "position": 0,
  "line": 2,
  "correction": { "kind": "transfer", "category": "Savings", "reference": "move-42" }
}
```

Only new and updated rows without a preserved manual correction are editable. Use `"reset": true` in place of `correction` to restore the file values. Omitted versions default to zero. An edit or a rule applied to a draft increments `reviewVersion`. Fetch the new preview after a conflict and check it before applying. A filter narrows the response only.

Use `DELETE /imports/{importId}?version=N` to discard an invalid, stale or pending preview and its decisions. An applied import returns HTTP 409, even if all its rows were duplicates. Its rows can link to the current activity through `transactionId` and show the current classification in `current`. Original source values remain available.

### Transaction rules

A rule belongs to one account. Active rules run on new manual entries and statement previews according to their source setting. Lower priority numbers run first, followed by older rules on ties. The first applicable match normally stops processing. Set `continue` to true to let subsequent rules fill unset fields and add distinct tags. Rules always match the source values. Description matching ignores case unless `caseSensitive` is true. Amount limits include the endpoints and use the absolute amount in account currency.

A rule can classify, categorize, set tags, rename a merchant or ignore matches in reports. For example, `"rename": "Art school"` supplies a display name while leaving the original reference available for matching and review. `"ignore": true` keeps transactions visible and removes them from budgets and cash flow. Balance checks still count posted entries by default. Transfers should use the transfer classification so they can be matched.

An entry’s personal display name, tags and reporting choice take precedence over the corresponding rule fields. To include a purchase that a rule ignores, set `details.ignored` to `false`. Omit the field to follow the rule again. The effective display name appears in `entry.description`. Read the original from `sourceValues.description` when present. The effective reporting choice is `details.ignored` if present, then `rule.ignore`, then false.

Use `match: "group"` with an empty pattern to combine conditions. Each group joins its terms with `all` or `any`. For example, this group matches purchases of at least 15 at merchants containing Market or Bakery.

```json
{
  "mode": "all",
  "terms": [
    { "field": "amount", "operator": "gte", "value": "15.00" },
    { "mode": "any", "terms": [
      { "field": "description", "operator": "contains", "value": "Market" },
      { "field": "description", "operator": "contains", "value": "Bakery" }
    ] }
  ]
}
```

Put this object in `definition.conditions` and select `direction: "out"`. Use at least one action from kind, category and tags. When testing a single rule against existing records, blank actions keep their existing values. Supplied tags replace earlier suggestions. Your own tag edits, including an explicit empty list, override rule tags. Manual classifications are protected. A rule cannot turn a sale with known cost basis into another kind. Use `draft: true` with `enabled: false` to save conditions for testing without applying them.

Use `POST /rules/test` to see the effect of one rule. Replace the example account ID with one from `GET /accounts`.

```json
{
  "accountId": "a56c7ab8-f810-45d6-8ba7-41698a8d34ed",
  "definition": {
    "name": "Recurring savings", "priority": 100, "enabled": true,
    "source": "import", "match": "starts_with", "pattern": "RECURRING TRANSFER TO SAVINGS",
    "direction": "out", "minimum": null, "maximum": null,
    "kind": "transfer", "category": "Savings"
  }
}
```

By default, the test uses the current activity source for that account. Add `importId` to test a saved preview or just the transactions whose latest revision came from that applied import. The result reports matched, protected and changed counts, up to five before-and-after examples and a token. A test leaves the database unchanged.

- Send the same body to `POST /rules` to save the rule for future matches. To apply this rule directly to the tested records as well, add the returned token as `applyToken`. The server rechecks the selection and commits both changes together. If the matches have changed, repeat the test and review the result.
- Read `GET /rules` for the selected views and data mode. Replace a rule with `PUT /rules/{ruleId}`, including its current `version` in the body. Set `enabled` to false to pause it. Use `DELETE /rules/{ruleId}?version=N` to remove it. Editing, pausing or deleting a rule leaves past results intact unless you explicitly apply a tested change.
- `GET /accounts/{accountId}/categories` suggests up to 50 frequently used labels from current activity and saved rules. You can also enter a new category name.

### Upload a file in parts

Each JSON request fits within 2 MiB, including escaping. For larger files, send UTF-8 fragments to `POST /accounts/{accountId}/imports/uploads`. A part can end inside a quoted record. Keep complete Unicode characters and preserve newlines between parts. Do not repeat headers.

1. Send `sourceId`, `part: 0`, `content` and `final: false`. The API returns `uploadId`, the accepted count `parts` and `complete`.
2. Include the same source and returned upload ID in each subsequent request. Set `part` to the previous response's `parts` count. Wait for each response. Send `final: true` with the last fragment. A single-part upload can use `final: true` on part 0.
3. Use `uploadId` in place of `csv` for inspection and preview. The API binds the upload to the user, workspace, account and verified source. It rejects incomplete uploads, repeated parts and gaps. After a lost acknowledgement, discard the draft and start a fresh upload.
4. Use `DELETE /accounts/{accountId}/imports/uploads/{uploadId}` to discard a draft. Creating a preview consumes the upload in the same database transaction. Check **Recent imports** after an interrupted save before submitting the file again.

### Mapping example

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

Read the current activity with `GET /accounts/{accountId}/transactions?offset=0&limit=10`. Entries are ordered by transaction date, then observation time, newest first. The optional page size is 1 to 500. Omitting it returns the remaining entries. Both GET and POST accept `sourceId` in the query. Pass the activity source shown on the account to prevent a switch in another tab from changing the destination. On HTTP 409 with `activity_source_changed`, reload the account and check its sources before continuing.

Use `GET /transactions/{entryId}` to inspect the applied source revisions. `PUT /transactions/{entryId}/classification` accepts a correction containing kind, category and reference. Changes to the source preserve this correction. Send `{"reset":true}` to remove the correction or rule result and restore the latest source classification.

To avoid overwriting a newer edit, send the last reviewed values in `previous` with either a correction or a reset. Copy `revision` and `corrected` from the transaction and the other three fields from its effective `entry`. A changed revision or classification returns HTTP 409 with `transaction_changed`. Review the current transaction before retrying.

To save a classification and mark it reviewed together, include `"reviewed": true` and the transaction's current `reviewKey` in the same request. Use `false` to return it to review. If another edit changes the key, neither change is saved. Omit `reviewed` to leave the review status and detail version alone.

```json
{
  "previous": { "revision": 1, "corrected": false, "kind": "expense", "category": "Other", "reference": "" },
  "correction": { "kind": "expense", "category": "Groceries", "reference": "" }
}
```

### Remove or restore a manual entry

Open a manual transaction and choose **Remove manual entry**. Confirm the amount and account. PennyOS leaves the dated balance, source history and saved schedule alone. The entry stops contributing to reports, balance checks and budgets. To bring it back, open **Removed manual entries** in Transactions for that period or in the original account. Restoring also brings back notes, tags, reviews and any split.

An imported entry stays tied to its statement. Use **Edit details** to ignore it in cash flow or correct its classification. To fix a statement itself, review and apply an updated file with the same transaction IDs.

For API clients, use `PUT /transactions/{entryId}/removal` with the most recent `reviewKey` and `removed` set to `true`. The same endpoint with `false` restores the entry. Get the new key from `GET /transactions/removed`. That list uses the selected views, accounts and effective transaction dates. Use `offset` and `limit` to page through it. Omitted dates default to the current month through today. The original external ID remains reserved so an old retry or a CSV with the same ID cannot silently recreate a removed transaction.

## Verification

With a freshly migrated disposable database and the test URLs from the [API guide](../README.md), run `go test -count=1 -v ./internal/finance`. The PostgreSQL suite checks inspection without persistence, scoped account filtering, preserving mapped source values, generated IDs, an injected failure during the final status update, a clean retry, duplicate and overlapping files, preserved corrections and cross-workspace denial. It also exercises invalid dates, currencies, malformed rows, line 502, multi-megabyte uploads, stale decisions on later pages, cancellation, expiry, manual retries, preview deletion, rule priority, matching across pages and rollback of stale confirmations.
