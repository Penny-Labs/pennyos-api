# Phase 1–6 verification

The first private testing checkpoint joins the Go API, PostgreSQL and the [Nuxt UI](https://github.com/Penny-Labs/pennyos-app). These results are from local verification on December 21, 2026. All identities, accounts, connections and statements were disposable examples. No real institution or provider sandbox was used.

## What each phase adds

The commit IDs below identify the feature changes in their respective repositories. Later commits add regression checks, packaging and documentation.

| Phase | API | UI | What the checks establish |
| --- | --- | --- | --- |
| 1. Identity and isolation | `9db0352`, `399e731`, `0390e5d` | `c85871a`, `05a6fb1` | Operator enrollment, password and MFA, standalone passkey, recovery, logout, named workspaces, default-off settings and denied access between users and workspaces. |
| 2. Financial records | `614b288` | `249770d` | Exact amounts, account types, dated observations, source choices, position statements, unknown basis and separate sample records. |
| 3. Entry and import | `ae9feca` | `c62d01e` | Atomic CSV apply, duplicate and overlapping files, durable outcomes, recovery from an interrupted response and preserved corrections. |
| 4. Optional views | `6fd45fe` | `b412a6b` | Independent opt-ins, two businesses, joint accounts, disabling and re-enabling views, retained data and single-manager ownership. |
| 5. Activity | `d5a30f9` | `c8b87f5` | Filtered income, spending, categories, debt and investment detail. Movements reconcile when evidence is present. Ambiguous or missing matches remain visible. |
| 6. Overview | `d107ba7` | `de662a8` | Net worth, holdings, embedded debt, business stakes, changes by account, exact dates, gaps, partial subtotals and unsupported currency conversion. |

See the [financial model](financial-records.md), [import contract](imports.md), [reporting rules](reports.md) and [OpenAPI document](../api/openapi.yaml) for supported inputs and outputs.

## Phase 1–6 review

The six pairs of roadmap issues contain 76 acceptance criteria. The table links each pair to the checks for this checkpoint. The browser test files are in the [UI test directory](https://github.com/Penny-Labs/pennyos-app/tree/main/tests). The coverage below applies to local sign-in, manual data and statement imports.

| Phase and acceptance criteria | What to verify | Evidence |
| --- | --- | --- |
| 1 · [API](https://github.com/Penny-Labs/pennyos-api/issues/3) · [UI](https://github.com/Penny-Labs/pennyos-app/issues/3) | Revoking a session closes access to private records even when the workspace list cannot reload. A different user cannot reopen the previous user's report. | [Identity and workspace isolation](../internal/identity/integration_test.go), `identity.live.ts`, `access.spec.ts` |
| 2 · [API](https://github.com/Penny-Labs/pennyos-api/issues/4) · [UI](https://github.com/Penny-Labs/pennyos-app/issues/4) | Declining an uncertain match releases the reference. Verified sources stay protected by the API and database. Reassigning balance or holdings selects the new source without removing observations. | [Account lifecycle](../internal/finance/integration_test.go), [source review](../internal/finance/source_history_test.go), `accounts.live.ts` |
| 3 · [API](https://github.com/Penny-Labs/pennyos-api/issues/5) · [UI](https://github.com/Penny-Labs/pennyos-app/issues/5) | Inspect and categorize all 501 purchases in one statement. Page through saved activity, revisit an older failed import and delete it without losing a neighboring applied import. Retry an interrupted response and protect the latest edit from a stale tab. | [Imports](../internal/finance/imports_test.go), [paged decisions](../internal/finance/import_rows_test.go), [review and rules](../internal/finance/review_test.go), `imports.live.ts`, `statement.live.ts` |
| 4 · [API](https://github.com/Penny-Labs/pennyos-api/issues/6) · [UI](https://github.com/Penny-Labs/pennyos-app/issues/6) | Try all four feature combinations, reload a joint view and disable a selected business outside the open tab. The disabled view cannot load records. Re-enabling it retains ownership and history. | [Selection and retention](../internal/finance/selection_test.go), `contexts.live.ts`, `overview.live.ts` |
| 5 · [API](https://github.com/Penny-Labs/pennyos-api/issues/7) · [UI](https://github.com/Penny-Labs/pennyos-app/issues/7) | Follow both sides of a payment or owner movement. Verify that a later sale with basis cannot inflate income under an earlier correction. Check that old totals are hidden while corrections recalculate. | [Cash flow and debt](../internal/finance/cashflow_test.go), `activity.live.ts`, `overview.live.ts` |
| 6 · [API](https://github.com/Penny-Labs/pennyos-api/issues/8) · [UI](https://github.com/Penny-Labs/pennyos-app/issues/8) | Follow imported and manual transactions to Overview and back to the spending records. Check the independent reported balance, portfolio, embedded debt, ownership, incomplete history and restored records. | [Overview](../internal/finance/overview_test.go), `imports.live.ts`, `overview.live.ts`, `restore.paired.ts` |

### Upgrading an existing database

The upgrade rehearsal started with the schema 8 API at `dbea549`. Running `make integration-check` against a fresh PostgreSQL 18.7 database supplied disposable records. After running the current API's `migrate up` against the same database, the ledger changed from 8 to 9 and remained clean. Counts and checksums of the complete rows matched before and after in 11 tables. These included 34 users, 45 workspaces, 63 accounts, 65 sources, 58 valuations, 5 position statements, 42 imports, 5,235 import rows, 1,740 transactions, 1,743 revisions and 4 rules.

Use the [upgrade and recovery instructions](deploy-and-test.md) before testing with a database you intend to keep. The integration suite requires its own disposable database.

## Reproduce the checks

Run API commands from this repository. For PostgreSQL tests use an empty, disposable database and the three [test settings](../README.md#build-and-check). Run the initial readiness test once per fresh database. Keep those settings exported for the race check. Database-backed cases can skip when their test URLs are absent.

| Command or procedure | Observed result |
| --- | --- |
| `go mod tidy -diff`, `make check`, `golangci-lint run ./...` | No module difference. Build, vet, tests and lint passed. |
| `make contract-check` | All five selected HTTP contract checks passed. The database-backed financial tests also validate responses against OpenAPI. |
| `make integration-check` | Readiness changed from HTTP 503 to 200 after migration. Identity and finance suites passed with a distinct restricted runtime login. |
| `go test -count=1 -race ./...` | Passed including the PostgreSQL-backed cases. Reusing a single connection did not preserve a previous workspace scope. |
| `make e2e-test` with a locally built image and isolated PostgreSQL network | The running image became ready after the same image ran the migration. |
| Upgrade a populated schema 2 database | A clean schema 6 ledger, two users, two workspaces, one remaining membership and one encrypted fixture credential. Counts matched before and after. |
| `helm lint chart/ --strict` with default and example values, `helm template` and `helm package` | Both sets rendered and the package built. The paired install commands were also rendered with example image digests and checked for Secret references and private Services. |
| `bash chart/tests/kind-smoke.sh` | Fresh install, upgrade, failed migration and isolated restoration passed. A dirty migration kept readiness at 503. The recovered release served the original fixture while the failed database remained available for diagnosis. |

From the sibling UI checkout, follow [the browser test prerequisites](https://github.com/Penny-Labs/pennyos-app#check-the-ui). Run the fixture suite after building. Use `yarn test:paired` to provision a fresh, isolated environment for the real API. Repeated enrollment trials against a reused database can reach the login attempt limit.

| Command or procedure | Observed result |
| --- | --- |
| `yarn install --immutable`, `yarn lint` and `yarn check` | Installation, lint, TypeScript and the production Nuxt build passed. |
| `yarn test:e2e` | 20 Chromium tests passed using a fixture API. These cover readiness, the gated previews, private navigation, delayed responses and error handling. |
| `yarn test:unit` | All five calculation, price history and classification tests passed. |
| `yarn test:paired` | 18 Chromium and API scenarios passed with the built server and PostgreSQL. A second user in the same browser could not reopen a saved report in either tab. Direct access returned 403. |
| `yarn test:paired --browser=webkit --grep-invert 'enroll, create and switch'` and the same command with `--browser=firefox` | 17 scenarios passed in each engine. The excluded passkey journey requires Chromium's virtual authenticator. |
| `tests/restore.paired.ts` in the paired suite | A separate database restored with `pg_dump` and `pg_restore` required a fresh login. Both optional settings survived. The $900.50 joint balance and $100.00 business account totaled $1,000.50, with $30.00 spending counted once. The restored workspace allowed declining a proposed match and kept its verified source. Original MFA and encrypted fixture access worked. After revocation the fixture read returned 404. |
| `bash chart/tests/render.sh` and `bash chart/tests/kind-smoke.sh` | The UI chart rendered and packaged. Chromium reached the pair through Envoy Gateway, enrolled, signed in with MFA, imported a file, reloaded and signed out. The UI detected an API outage and recovery. Upgrade, rollback and uninstall passed. |
| `./scripts/local-app.sh up`, `down` and `up` in the API checkout | Only the UI port was published on loopback. After removing and recreating the containers, the same authenticator unlocked the original workspace, imported activity and reported balance. |

## Independent examples and accessibility

- The [sample CSV](examples/checking.csv) has four unique external IDs. $5,200.00 less $2,300.00 rent and $150.50 groceries leaves $2,749.50. The $500.00 transfer is unmatched and contributes nothing to income or spending. A separate $1,250.50 statement balance remains unchanged.
- A mobile import followed by a manual toll showed $1,500.00 of income and $17.88 of spending. The spending link returned the corrected $15.63 purchase and $2.25 toll exactly once. Net income was $1,482.12 and the independent statement balance stayed at $1,450.20.
- A separate Chromium run imported a 2,877,862-byte CSV with 25,000 distinct purchases of $1.25 each. Both the first upload and its replay used 22 parts. The largest request body was 135,834 bytes. The final page showed rows 24,981 through 25,000. Applying the replay reported 25,000 duplicates. PostgreSQL contained 25,000 transactions, 25,000 source revisions and zero upload parts. Overview reported $31,250.00 of spending and the original $1,450.20 balance.
- With Personal and Household selected, a joint expense contributed $42.00 of spending and two owner movements had no visible counterpart. Adding the business matched both sides of the $125.00 contribution and $65.00 withdrawal. Only $300.00 of client income and the $42.00 expense contributed to the $258.00 net.
- The authenticated overview fixture has $86,400.00 of assets and $26,400.00 of debt, giving $60,000.00 net worth. Investment accounts are already part of those assets. The complete April 1 balance was $54,000.00. The incomplete April 15 observation is a gap. April 30 shows a $6,000.00 increase from the first complete date.
- Separate examples cover a $100.00 card purchase followed by repayment, a $500.00 internal transfer, unknown sale basis and an amount of $9,007,199,254,740,993.45. See [finance tests](../internal/finance) and the [browser scenarios](https://github.com/Penny-Labs/pennyos-app/tree/main/tests).
- Chromium checked overflow at 320, 390, 768 and 1440 CSS pixels. Keyboard checks included workspace selection, toggles, forms, financial links, supporting records and the table alternative to history. Paging moves focus to the new rows or import list. Escape closes a transaction while details are still loading. Navigation exposed one current page.
- A separate axe-core 4.14.1 scan in Chrome covered 12 signed-in screens and five dialogs at 390 and 1440 pixels. All 34 checks reported no violations or horizontal overflow. Passkey checks used a virtual Chromium authenticator. Physical passkeys and a human screen-reader session remain unverified.

## Import review and chart checks

For the schema 8 update, the UI suite passed 20 fixture tests and 18 paired scenarios. Run `yarn test:unit` in the UI checkout to check the amount calculations, statement ordering, missing prices and classification choices separately. The [import guide](imports.md) describes the PostgreSQL tests for review, deletion and rule matching.

These additional checks used disposable workspaces and the production builds.

- **Upgrade and recovery.** The schema 6 importer saved a rejected header, a rejected 501-row file, a pending transfer and an applied purchase. After migration to schema 7, a 684-row file was applied. On schema 8, removing both failed imports survived a reload. The older preview accepted a correction and applied successfully. The applied purchases were editable and their import history stayed protected. The 684 purchases at $2.35 plus the original $4.20 purchase produced $1,611.60 of spending. The transfer stayed separate.
- **Categorization.** A second 684-row statement contained 76 transfers and 608 purchases. Two tested rules classified the transfers as savings and the purchases as dining. The result was $1,915.20 of spending at $3.15 per purchase, with no transactions left unclassified. Repeat imports preserved manual edits.
- **Chart interaction.** Selecting a column and selecting a date in the table both opened the corresponding activity. A corrected statement supplied the latest price for that date. A missing holding left a gap. A change from $9,007,199,254,740,993.45 to $9,007,199,254,740,993.46 remained visible as one cent.

## Scope of this checkpoint

Manual records and mapped statement files supply financial data. There is no bank synchronization, price feed, currency conversion, trading, invitation workflow or tax calculation. Each private workspace has one manager. The first reporting currency is USD. Dates, omitted values, unmatched movements and source coverage remain visible.

These checks demonstrate local behavior on fictional data. They establish neither a production capacity target nor a retention policy for customer data. The next step for a tester is a [private installation and recovery rehearsal](deploy-and-test.md) with their own host, secrets and backups.
