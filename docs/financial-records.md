# Financial records

After signing in, select a workspace from `GET /v1/workspaces`. Financial requests use `/v1/workspaces/{workspaceId}/finance` and recheck access inside the database transaction. All examples in this guide use relative paths. See [OpenAPI](../api/openapi.yaml) for the full contract.

Start with `POST /accounts`. A checking account with an opening balance can use this body.

```json
{
  "name": "Checking",
  "kind": "bank",
  "currency": "USD",
  "owner": "personal",
  "included": true,
  "method": "reported",
  "opening": { "date": "2026-04-30", "amount": "1250.50" }
}
```

Use `?mode=fixture` consistently for sample data. This creates a separate set of records even in the same workspace. Requests default to actual records. The API rejects simulation modes. A source label is a human description of a statement. It cannot connect an institution.

## What you can record

| Kind | Interpretation | Activity | Positions |
| --- | --- | --- | --- |
| Bank | Signed deposit balance | Yes | No |
| Card, loan | Positive amount owed | Yes | No |
| Brokerage, retirement, HSA | Reported equity or complete holdings | Yes | Yes |
| Asset, property | Dated manual valuation | No | No |
| Liability | Positive amount owed | No | No |

Send monetary values as decimal strings, including zero. The API accepts up to 16 whole digits and two fractional digits. USD, CAD, EUR, GBP, AUD and CHF are supported. Currency is fixed per account. Prices and tax lots are outside this model. Supply each position's total market value, quantity to eight decimal places, and total cost basis when known. Excess fractional digits are rejected. Unknown values use JSON `null`. The system uses a UTC calendar date for valuations and records a separate observation timestamp. A valuation older than 30 days is marked stale.

Append observations with `POST /accounts/{accountId}/valuations` or submit a complete dated position list with `POST /accounts/{accountId}/positions`. A later observation on the same date corrects that date while retaining the original. A missing statement means no holdings information. An explicit empty list means the account held nothing. For component valuation include cash as a position with symbol CASH, quantity 1 and its cash value. Missing component values leave the total unknown. Reported equity takes precedence when the method is reported. In either method only one balance per account contributes.

## Reconcile sources

Each new account starts with a verified Manual source. Submit a statement label and a non-secret reference to `POST /accounts/{accountId}/sources`. Never enter a password, token or complete account number. A reference for the same source can belong to only one account in this workspace and data mode. An unconfirmed match supplies no financial data.

Use `PUT /accounts/{accountId}/sources/{sourceId}` to confirm the match and specify the fields it should supply. Each field has one authoritative source. Changing it keeps all prior observations and leaves the other fields untouched. To restore authority, assign the field back to its previous source. Separate basis data must match the holdings statement by date, symbol and quantity. The API reports missing or conflicting basis as unknown. The account detail includes all source observations and the field choices.

The account's type and currency are fixed. Edit its name, inclusion and valuation method with `PUT /accounts/{accountId}`. Use `embeddedIn` on a liability only when a specific reported asset value already reflects that debt. An embedded debt and its parent must have the same currency, data mode and owner. Remove that link before moving the parent to a different owner.
