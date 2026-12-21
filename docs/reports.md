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

Net is income less spending. The category list reconciles those two totals directly. An empty category denotes uncategorized activity. Net does not predict a bank balance. For example, a $100 credit card purchase records $100 of spending. Paying that bill moves cash and changes debt. Neither side of the payment adds spending. Enter interest paid separately as an expense when the statement provides that split.

To reconcile a movement, use the same unique matching reference on its two sides. The selected period must contain exactly two eligible movement records on distinct accounts with equal and opposite nonzero amounts. Open the counterpart ID to inspect the other side. A missing side or reference is unmatched. Conflicting amounts, repeated references or a same-account pair are ambiguous. A filtered, excluded or hidden account cannot reveal a counterpart. Use a [classification correction](imports.md) to fix the kind, category or reference.

## Coverage and debt

The coverage list gives each activity source's first and last recorded dates and row count for the period. A last activity date over 30 days before the end is stale. An empty period has no evidence of activity. A zero total alone does not establish a complete statement. Check unclassified amounts, missing counterparts and omitted accounts before using the totals.

Gross debt is the sum of known included card, loan and other liability balances through the selected end date. When none are known the total is unknown. Each debt carries its effective date, staleness, payment record IDs and any link to an asset that already deducts it. Gross debt still includes those linked obligations. Recording a payment never fabricates a new dated balance.
