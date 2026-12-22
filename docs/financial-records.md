# Financial records

After signing in, select a workspace from `GET /v1/workspaces`. Financial requests use `/v1/workspaces/{workspaceId}/finance` and recheck access inside the database transaction. All examples in this guide use relative paths. See [OpenAPI](../api/openapi.yaml) for the full contract.

Start with `POST /accounts`. A checking account with an opening balance can use this body.

```json
{
  "name": "Checking",
  "institution": "Wells Fargo",
  "kind": "bank",
  "currency": "USD",
  "owner": "personal",
  "included": true,
  "method": "reported",
  "opening": { "date": "2026-04-30", "amount": "1250.50" }
}
```

The optional `institution` field lets you name two accounts “Checking” and distinguish Wells Fargo from Chase. Use the account ID for transactions, rules and imports. Editing the bank name keeps that ID and the account history. On `PUT /accounts/{accountId}`, omit `institution` to keep it or send an empty string to remove it. Saving a name only updates local records.

### Bank icons

The picker searches names locally. For a recognized result, the UI can request an icon such as `GET /institutions/chase/icon`. After checking workspace access, the API looks for an icon on the institution’s public HTTPS page, then tries `/favicon.ico`. It accepts only directory IDs. Neither a manually entered name nor a URL can supply a network destination.

The website sees your server’s public IP address. It receives no account data, cookies, search text or credentials. This feature requires outbound DNS and HTTPS for icons only. Blocking egress leaves account entry and statement imports available with initials. The API returns supported raster icons with `Cache-Control: no-store`. It does not retain the images, include them in backups or connect to online banking.

The [common institutions](../internal/institution/brands.tsv) and [U.S. directory](../internal/institution/registry.tsv) contain IDs and hostnames. To refresh the latter, download `financial_institutions.json` from the [pinned registry revision](https://github.com/Lend-Pathway/us-financial-institution-registry/tree/eeee14564f33e4c915ff68dcdf5ac48c301da8a9) and run the following commands. Review the hostnames and [license](../internal/institution/LICENSE-registry.txt) before committing. Only unambiguous names with websites are eligible.

```sh
python3 scripts/institution-sites.py < financial_institutions.json > internal/institution/registry.tsv
go test ./internal/institution
```

For an optional check against four public bank sites, run `go test -tags=websites -count=1 -v ./internal/institution`. The standard suite uses simulated websites.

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

For a proposed match on the wrong account, use `DELETE /accounts/{accountId}/sources/{sourceId}`. This releases the reference so you can propose it on the correct account. If the match has already been verified, the request returns HTTP 409 and keeps the source and its history.

Use `PUT /accounts/{accountId}/sources/{sourceId}` to confirm the match and specify the fields it should supply. Each field has one authoritative source. Changing it keeps all prior observations and leaves the other fields untouched. To restore authority, assign the field back to its previous source. Separate basis data must match the holdings statement by date, symbol and quantity. The API reports missing or conflicting basis as unknown. The account detail includes all source observations and the field choices.

The account's type and currency are fixed. Edit its name, inclusion and valuation method with `PUT /accounts/{accountId}`. Use `embeddedIn` on a liability only when a specific reported asset value already reflects that debt. An embedded debt and its parent must have the same currency, data mode and owner. Remove that link before moving the parent to a different owner.

Archive an account with `POST /accounts/{accountId}/archive` and an empty JSON object. First unlink embedded debt, recurring items and savings goals in all selected or combined views. Archiving removes the account and its transactions from current and historical reports, import lists and rule lists. Its stored history and source references remain reserved. To bring the records back, find the account in `GET /accounts/archived` and send an empty JSON object to `POST /accounts/{accountId}/restore`. Both operations respect the workspace, active views and data mode.

## Personal, Household and Business

A workspace name has no effect on its features. The owner can turn each optional feature on or off independently in Settings. These views organize the same private workspace for one manager. They grant no invitations or access to another user's records.

Use `views=personal` by default. A comma-separated selection can also include `household` and individual authorized IDs returned by `GET /businesses`. A disabled or unknown selection is rejected. The available businesses are separate in actual and sample modes.

| Account owner | Personal | Household | Selected business |
| --- | --- | --- | --- |
| Personal | Included | Hidden | Hidden |
| Joint | Included when Household is enabled | Included | Hidden |
| Household | Hidden | Included | Hidden |
| Business | Hidden | Hidden | Included only in the matching business |
| Personal ownership stake | Included when Business is enabled | Hidden | Hidden |

A combined selection is a union by account ID. A joint account and its activity appear once. Turn off inclusion to keep the record available for inspection while excluding it from summaries. Changing an owner moves the existing account with its observations and transactions. Disabling Household hides both household and joint accounts. Disabling Business hides the businesses, their accounts and personal ownership stakes. This also blocks new entries, import previews and applies against hidden accounts. Re-enabling the feature restores access.

Create a business with `POST /businesses` and a name. Its optional percentage describes your ownership. It is unknown until supplied and never used to invent a valuation. To include an independently valued interest, add one Personal account of kind `ownership`, select the business, and record a dated value for your stake. Enter the value of your own interest directly. When selecting the underlying business together with Personal, the business accounts take precedence over that stake. The combined financial position therefore includes the selected business at full account value. Review Personal separately for your ownership value.

Read [the report guide](reports.md) to trace income, spending and debt back to these records.
