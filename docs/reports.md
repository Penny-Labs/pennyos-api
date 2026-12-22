# Read and reconcile a financial report

Use the same signed-in workspace, views and data mode as [your financial records](financial-records.md). All paths below are relative to `/v1/workspaces/{workspaceId}/finance`. The API returns strings for monetary amounts. Keep them as decimal values. An unknown amount is `null`.

## Select the scope

For example, `GET /activity?from=2026-04-01&through=2026-04-30&views=personal` returns activity for April and debt observations available through April 30. Dates are inclusive UTC calendar dates. The end defaults to today. The start defaults to the first day of the end month. Use `accounts=id1,id2` to narrow the selection. A filter outside the authorized view fails the request. A repeated ID adds nothing. The response includes the resolved period and IDs.

Totals are in USD. Excluded accounts and accounts in other currencies remain available for inspection with an omission reason. No exchange rates are assumed. Sample records require `mode=fixture` and have a separate account set. A selected account's activity comes only from its verified activity source.

## Where did the money go?

Each record contains the signed source amount, the effective classification, its treatment and any contribution to the corresponding total. Open `GET /transactions/{entryId}` for the original and corrected values. The report never infers tax treatment.

| Classification | Treatment |
| --- | --- |
| Income, interest received, dividend | Positive amounts increase income. |
| Expense, refund | A negative expense increases spending. A positive refund reduces it. The category can have a negative net amount. |
| Unclassified, or signs contradicting one of these classifications | Kept for review outside totals. |
| Sale | Nonnegative proceeds are separate. Known gain or loss is proceeds less supplied cost basis. No basis means no gain estimate. |
| Distribution | Nonnegative cash distributions are separate until classified more specifically. |
| Investment buy, reinvestment | Investment activity only. Recording a dividend and its reinvestment adds income once. |
| Transfer, card or loan payment, deposit, withdrawal, owner contribution or withdrawal | Cash movements. No contribution to income or spending, even if the other side is missing. |

An updated statement may supply a sale and its cost basis after you classified an earlier version as income or another kind. The previous correction stays visible. The record is marked `uncertain` and stays outside the totals until you review the conflict. Choose the sale classification or restore the latest source to use the reported proceeds and basis.

Net is income less spending. The category list reconciles those two totals directly. An empty category denotes uncategorized activity. Net does not predict a bank balance. For example, a $100 credit card purchase records $100 of spending. Paying that bill moves cash and changes debt. Neither side of the payment adds spending. Enter interest paid separately as an expense when the statement provides that split.

To reconcile a movement, use the same unique matching reference on its two sides. The selected period must contain exactly two eligible movement records on distinct accounts with equal and opposite nonzero amounts. Open the counterpart ID to inspect the other side. A missing side or reference is unmatched. Conflicting amounts, repeated references or a same-account pair are ambiguous. A filtered, excluded or hidden account cannot reveal a counterpart. Use a [classification correction](imports.md) to fix the kind, category or reference.

The `incomeCount` and `spendingCount` fields count contributing records. A zero total can represent offsetting transactions. The UI offers links to the supporting records only when they exist. If all entries need review, use **Review classifications** before interpreting the totals.

The Activity chart groups signed amounts from included USD records by day, or by month for periods longer than 62 days. It includes transfers and entries awaiting review, so money in and money out can differ from income and spending. Select a column or a date in the table to see the underlying rows. Search and record filters leave the period totals unchanged.

## Coverage and debt

The coverage list gives each activity source's first and last recorded dates and row count for the period. A last activity date over 30 days before the end is stale. An empty period has no evidence of activity. A zero total alone does not establish a complete statement. Check unclassified amounts, missing counterparts and omitted accounts before using the totals.

Gross debt is the sum of known included card, loan and other liability balances through the selected end date. When none are known the total is unknown. Each debt carries its effective date, staleness, payment record IDs and any link to an asset that already deducts it. Gross debt still includes those linked obligations. Recording a payment never fabricates a new dated balance.

## What is the selected position worth?

Use `GET /balance-sheet` for net worth, portfolio value, account composition, dated observations and changes. It accepts the same date, view and account filters as `GET /overview` and skips transaction reads. Start with `composition`. Each line includes the account, its authoritative source, positions when available and the reason it contributes or stays out.

1. Resolve the union of accounts in selected views and apply the optional account filter. Excluded accounts contribute nothing. A personal stake stays out whenever its underlying business view is selected, even if a narrower account filter leaves out some business accounts. Choose Personal without that business to review the stake.
2. Take the latest authoritative value on or before the end date. For reported equity, holdings are supporting detail only. For component valuation, use the sum of the complete positions statement, including any cash position. An explicit unknown replaces a previous known observation. Missing or mismatched basis does not change market value.
3. Add signed assets, including overdrafts. Deduct positive balances owed. A liability linked to a selected, included parent stays in gross debt and contributes nothing separately to net worth. If that parent has no valuation the position remains incomplete. When the parent is excluded or outside the filter the debt stands on its own.
4. The portfolio is the subset of brokerage, retirement and HSA values already reflected in assets. Cash in these accounts is part of equity. Never add the portfolio to the asset total a second time.

Each measure reports its expected and known account counts, unconverted currency count, stale count and range of effective dates. `value` requires at least one eligible account and complete coverage. `knownValue` is the USD subtotal of available observations, or null when none are known. A zero observation counts. A stale observation still contributes with its date. Different dates can contribute to this current estimate. A missing statement, missing market value, absent exchange rate or unknown stake is never assigned a zero.

### Trace investment payouts

`GET /portfolio-income` returns recorded payouts in the selected period, grouped by investment account, month and transaction type. It uses the same date, account and currency filters as Activity. Each group counts transactions once and uses the included amount from any split. Dividends and interest count as income. Distributions stay separate. Reinvestments and sale proceeds are available under Activity. Use the group's dates, account, type and treatment to open its supporting transactions. No payout dates or amounts are predicted.

### Compare holdings to a target mix

`GET /portfolio-targets` reads the desired USD allocation for this workspace, data mode and set of financial views. It covers the full set of included USD investment accounts in those views. Changing report dates or narrowing the account filter leaves the plan alone.

Use `PUT /portfolio-targets` with the current `version` and a `targets` array. Each entry has a unique `symbol` and positive `percent` string with at most two decimal places. Percentages must total 100. A target can refer to a symbol without a current position. Use `CASH` for cash held inside an investment account. An empty array clears the mix. A stale version returns HTTP 409. This changes only the plan. Positions, account balances and activity stay untouched.

### History and changes

Activity, portfolio and net worth charts have table views with the exact values. In **Portfolio**, select a symbol to see unit prices derived from the latest holdings statement on each observed date. PennyOS divides position value by quantity and rounds the result to cents. A missing value or holding leaves a gap. These are recorded estimates. PennyOS does not request a live price or infer trades between statements.

History uses only actual authoritative observations in the requested range. For each date a net-worth point requires every contributing account to have a known USD value **on that date**. A portfolio point requires the corresponding investment accounts. A correction on a date supersedes the previous observation from that source. Incomplete points have null totals and retain their available observations. Dates with no observations have no row. No opening balance is reconstructed from transaction history.

`netChange` and `portfolioChange` compare the first and last complete snapshots in range for the relevant measure. The response gives both dates and the signed changes by account. Fewer than two complete dates means the change is unavailable. Transfer activity, deposits and withdrawals can all change portfolio value. The difference is not an investment return. Historical reports apply today's account inclusion, ownership, method and verified source selections to the recorded observations.

To verify these results on a disposable, migrated database, run `go test -count=1 -v ./internal/finance` with both test URLs. The combined example checks $235,525.50 in assets less $2,625 in separately deducted debt for $232,900.50 net worth. Its $29,350.50 portfolio is already in the asset total. A $60,000 mortgage already reflected in property equity takes gross debt to $62,625 and does not reduce net worth again.

## Compare a bank or card statement

Use `GET /accounts/{accountId}/balance-check` under the workspace finance path. Pass the activity `sourceId`, the date of the end-of-day `opening` balance and a later `through` date. The opening value must be known on that exact date. The check starts the next day and includes the closing day. A newer correction on either date takes precedence, including a correction to unknown.

A bank account with $500 at opening, $80 received and $35 paid has an expected balance of $545. A reported $540 closing balance gives a difference of −$5. For cards, charges increase the amount owed and payments reduce it. Without a dated closing amount, the expected amount is available and the difference is null. The check never writes a valuation.

The comparison uses edited posting dates and signed amounts. Pending entries stay out. Posted transfers, unclassified transactions and split purchases count once at their full signed value. Ignored activity can still have posted at the bank, so it counts by default. Set `omitIgnored=true` to skip fully ignored entries. Ignoring just one part of a purchase does not change its posted amount.

## Review transactions

You can correct a displayed name, posting date or amount, add notes, record a payment channel and assign tags. The latest statement and its original revisions stay available. Clear an override to follow the statement again. A changed date moves the transaction to the corrected period. A changed amount affects cash flow, while dated balance observations continue to determine net worth.

Pending and ignored rows remain searchable and exportable. They contribute nothing to cash flow, movement matching or debt payments. When both flags apply, the report counts the row as ignored. The tax-deductible flag is a personal label and has no effect on calculations. Account exclusions and unsupported currencies still take precedence.

Use `GET /overview` to add cash flow to the balance sheet. The API reads the selected activity one row at a time and keeps the five latest rows for display. Totals, categories and `cashFlowHistory` use the whole period. A recent transfer can match a much older row in the same selection. The amount of memory needed for grouping depends on the number of categories and distinct movement references.

Each history point gives inclusive `from` and `through` dates, income and spending. The API returns daily values for up to 62 days, monthly values for longer ranges through 60 calendar months, then yearly values. Very long selections combine years to keep the series bounded. Empty intervals show zero recorded activity. Refunds reduce spending in the interval when posted. Adding each column across the chart yields the corresponding total in `flow`.

`GET /activity` returns every detailed row in the selection for inspection and export. Limit the dates or accounts when you only need a subset. When saving details, send the revision and detail version that you reviewed. An HTTP 409 means another edit or an import has changed the record. Reload before retrying.

Use `GET /activity?importId={importId}` to review the transactions last added or changed by an applied file on the current activity source. With no start date, the report includes the file's current revisions across all dates. A duplicate leaves the original revision and its review status intact. A later changed statement entry reopens review. Other personal edits remain attached.

Use `POST /transactions/batch` with the selected IDs, their current `reviewKey` values and only the fields to change. The API checks every entry before committing the request. A stale or inaccessible target prevents any change in that request. A client that sends several requests should track each confirmed group separately.

For `PUT /transactions/{entryId}/splits`, send the current `reviewKey` and at least two parts. Use positive amounts that add to the magnitude of the signed entry. For example, a $30 purchase can have $20 of Books and $10 of Supplies. Ignoring Supplies leaves $20 of spending, one transaction and a $30 bank charge. A refund reduces spending. Use an empty parts array to remove a split. If a new statement changes the amount or type, the saved parts remain visible for review and the stale allocation stays out of totals until resolved.

## Plan spending

Use the planning endpoint to read or replace the budget and category collection for the current workspace, data mode and exact set of views. Personal, Household and their combined view each have their own plan. Changing the order of selected views does not change the plan. Send back the version from the read. An HTTP 409 means you need to review the latest plan before saving.

Each budget uses one supported account currency. Choose a spending target and expected earnings for each date range. Periods can extend into the future but cannot overlap within a budget. A child category draws from its parent's allocation. For example, a $300 Food allocation with $100 for Dining leaves $200 for other Food spending and counts $300 toward the target. Closing locks the period's settings. New statement activity can still change actuals. Deleting the whole budget removes its periods, including closed ones, and leaves the ledger intact.

`GET /budget-history` accepts the same dates, accounts and currency as the activity report. It reads one entry at a time and returns monthly and category totals without sending the transactions to the browser. The UI averages only months with qualifying activity. Review months with missing statements or partial imports before using an estimate.

Forecast uses the same response for the last three complete months. The `bills` subtotal is part of spending. It includes bill, subscription and utility categories as well as matches to saved bills in the same currency and account. An item without an account can match any selected account. A paused or cancelled item still identifies past payments. A dismissed suggestion does not. An expense matching both a category and a schedule counts once. Refunds reduce spending and ignored portions stay out.

The labels endpoint lists the categories and tags in use on current transactions and rules in the selected views. Rename or remove unused labels in the plan. Reclassify transactions and update dependent rules before removing an in-use label. The activity endpoint accepts an optional currency for comparisons. It defaults to USD and excludes other currencies without estimating exchange rates.

## Review recurring payments

The recurring endpoint compares the three most recent years of activity from included accounts in the selected views. It groups entries by account, normalized description and direction. It skips ignored and pending rows, refunds, transfers and investment activity. It recognizes weekly, biweekly, monthly, quarterly, semiannual and annual intervals, allowing some variation in posting dates. Two consecutive matching intervals are needed for the shorter cycles. Six-month and annual patterns need two observations. A changing amount can still be a recurring bill.

Use `GET /recurring?tracked=true&suggestions=false` to check only the history of saved, account-linked items. This includes the first recorded payment, even before there is enough history to infer an interval. Use `GET /recurring?tracked=true` to also look for new patterns.

Review suggested amounts, dates and source entries before adding an item to the schedule. Nothing is enrolled automatically. Saving or dismissing a suggestion, marking a bill paid and tracking cancellation or a rate review only update PennyOS. They never contact a provider or change a bank balance.

The schedule endpoint saves recurring items, savings targets and alert settings with the same per-selection isolation and version check as budgets. Savings progress can use a dated bank account balance or an amount entered by the user. No transfers are initiated.

Set **Single expense from** in Alerts to check the last 30 UTC dates, including today. `GET /expense-alerts` returns the schedule version and just the qualifying expenses, newest first. The saved USD limit applies to the contributing portion of each purchase. A $90 purchase with $34.75 ignored reaches a $55.25 limit but stays below $55.26. Pending transactions, refunds, excluded accounts and other currencies stay out. Clearing the limit stops the expense check.

The UI derives alerts from current local records. `GET /alert-state` and `PUT /alert-state` retain the signed-in user's choices for specific occurrences. A blank date dismisses an occurrence. A future date hides it until then. Restore it by removing its key from the versioned collection. A new occurrence can still appear.

### Personal credit score history

Use `GET /credit` and `PUT /credit` under the workspace finance path with only the Personal view selected. The signed-in user, workspace and data mode select the history. Save the full history with its current version. On a conflict, reload the list and reapply the change.

Each dated observation has a source, model and score. The combination of source, model and date must be unique. Keep the same labels when adding a newer observation to a series. A positive `dropThreshold` compares the newest pair in each series. A nonempty `reviewOn` sets a date for an in-app reminder. These are manually recorded observations. PennyOS neither requests a credit report nor calculates a score from transactions. Do not include identifying numbers or login details in the labels.
