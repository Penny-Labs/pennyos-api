# Local verification through phase 6

PennyOS runs with a Go API, PostgreSQL and the [Nuxt UI](https://github.com/Penny-Labs/pennyos-app). The checks below used disposable identities, accounts and statements on December 21–22, 2026. No bank connection or provider credentials are needed. For a hands-on trial, follow the [local finance walkthrough](https://github.com/Penny-Labs/pennyos-app/blob/main/docs/local-finance.md).

## Current builds for local testing

Use [API 70237a0](https://github.com/Penny-Labs/pennyos-api/commit/70237a0f27cb5cc1f5db2cd3e868626cc2a53da7) and [UI e410f9c](https://github.com/Penny-Labs/pennyos-app/commit/e410f9ca09c3100800db9763876a6fc220a1146a) for the [dashboard walkthrough](https://github.com/Penny-Labs/pennyos-app/blob/main/docs/first-workspace.md#read-the-charts) and [website icons](financial-records.md#bank-icons). These builds use schema 17. [Back up your local database and preserve its key](deploy-and-test.md#back-up-the-local-compose-app) before upgrading.

For a [private Helm installation](deploy-and-test.md#choose-the-builds-and-browser-address), use the images published by [API CI](https://github.com/Penny-Labs/pennyos-api/actions/runs/51007971085) and [UI CI](https://github.com/Penny-Labs/pennyos-app/actions/runs/51013462965). Both digests were checked in the registry and rendered in the installation examples. Both charts passed strict linting and packaging.

```sh
API_DIGEST=sha256:89074a021316429a52f56c26d60bc83c6814b830de5f1f833511195e519a1f38
UI_DIGEST=sha256:e0f914aa2ad1b8502ab65999ae60ee93d273cfe8316b4ce9fbab2bca624a4370
```

### Dashboard and bank checks

- The UI passed type checking, lint, 45 unit tests and 24 fixture-based browser tests. The production UI passed 60 Chromium scenarios against the Go API and disposable PostgreSQL 18.7 databases. They included a backup restored into a second database, followed by sign-in with the original authenticator.
- [Applying 684 purchases twice](https://github.com/Penny-Labs/pennyos-app/blob/e410f9ca09c3100800db9763876a6fc220a1146a/tests/timeline.live.ts) left 684 purchases of $1.25. Overview, categories and both Sankey diagrams accounted for $855. Selecting an interval preserved the account filter. Selecting an earlier period’s amount in Insights preserved the dates and bill exclusions.
- An active 20-day plan with $75.34 spent after refunds on day ten showed $150.68 projected against a $200 target. The actual series stopped on day ten. The full target disappeared when the user selected a subset of accounts or excluded bills.
- WebKit and Firefox each passed three runs of both offline demo scenarios. Automated axe-core checks found no WCAG 2.0 or 2.1 A or AA violations in 14 dashboard views at 390 and 1440 CSS pixels. The dashboard checks also included 320-pixel layouts.
- The opt-in API test retrieved public icons from Chase, Wells Fargo, Bank of America and 1st Bank of Sea Isle City. In Chromium, two accounts named “Checking” displayed the correct Chase and Wells Fargo icons through the signed-in UI. Their responses had `Cache-Control: no-store`. An unauthenticated request returned 401. A missing directory ID returned 404.
- The API passed build, vet, unit, race, database integration, contract and lint checks. The [timeline contract](reports.md) limits the number of plotted intervals while counting the full selection.

## Earlier bank-name checks on schema 17

The following checks used [API 7325df9](https://github.com/Penny-Labs/pennyos-api/commit/7325df902c4ae90c46665dbe1eb25fb740c5ad71) and [UI 1946224](https://github.com/Penny-Labs/pennyos-app/commit/194622407c9707e6bf8d66dd393630a7314f33b1). That UI bundled bank artwork. Current builds fetch available icons from the institution and fall back to initials.

### Upgrading accounts from schema 16

A local Compose installation at API `006d0a0` and UI `a2702c3` had two accounts named “Checking”, an archived card, one rule and an applied statement. After `make app-backup` and `make app-up` with the new builds, the migration ledger showed version 17 with `dirty = false`. All three accounts started with empty institutions. The first account’s sources and valuations were unchanged.

Selecting Wells Fargo and Chase in the account editor preserved both balances, the import and the rule. Importing the original purchase again counted a duplicate at Wells Fargo and a new purchase at Chase. Only the Wells Fargo purchase received the rule’s category. After restarting the app, we opened both purchases. Each showed the correct bank and logo even though the descriptions and amounts matched.

### Testing the original bank picker

- The API passed `make integration-check` on PostgreSQL 18.7, `go test -count=1 -race ./...`, `make check`, `make contract-check`, `go mod tidy -diff` and `golangci-lint run ./...`.
- The UI passed type checking, lint, 34 unit tests and 24 fixture-based browser tests. The production UI passed 55 Chromium scenarios against the local API. Firefox and WebKit each passed eight scenarios covering the [bank picker](https://github.com/Penny-Labs/pennyos-app/blob/194622407c9707e6bf8d66dd393630a7314f33b1/tests/institutions.live.ts), manual expenses, recurring bills, savings goals and portfolio accounts.
- Both Helm charts passed strict linting, rendering and packaging. The installation examples rendered the image digests above. The local Compose test used the published amd64 API, arm64 UI and PostgreSQL 18.7.
- Importing the same 684 purchases twice left $855 in spending. Restoring a backup into an empty database required a fresh sign-in and retained both institutions, $520 in balances, the purchases and a reviewed category edit. The old session, pending sign-in and unfinished upload were absent.
- Opening the bank picker loaded the local directory and artwork on demand. All 95 logos rendered without further image requests. Keyboard and touch selection worked, and a manually entered name survived a reload. Names saved in **My records** stayed out of **Sample records** suggestions. This UI uses the existing schema 17 institution field.
- Automated axe-core checks found no WCAG 2.0 or 2.1 A or AA violations in 11 account, import, rule and transaction views at 390 and 1440 CSS pixels. The account list and detail page fit widths from 320 to 1440 pixels with a 120-character name and a 120-character institution.

## Earlier local checks on schema 16

The previous test paired [API 41b7d2d](https://github.com/Penny-Labs/pennyos-api/commit/41b7d2dca59d0151a9c55882910fb97ff3229830) with [UI a2702c3](https://github.com/Penny-Labs/pennyos-app/commit/a2702c3c32f17fe56370986af3eeda983f72fd34). Before upgrading records you plan to keep, [back up the database and preserve its key](deploy-and-test.md#back-up-the-local-compose-app).

The Compose quick start builds both checkouts locally. For a [private Helm installation](deploy-and-test.md#choose-the-builds-and-browser-address), the following values pin the images published by [API CI](https://github.com/Penny-Labs/pennyos-api/actions/runs/50983149570) and [UI CI](https://github.com/Penny-Labs/pennyos-app/actions/runs/50983348023). The example charts rendered locally with these exact values. The API image targets Linux amd64. The UI index covers Linux amd64 and arm64.

```sh
API_DIGEST=sha256:1c6992707b7e94dc9f7ee047df901f03e6e1456b15cf31ed077bf07d2e2de6da
UI_DIGEST=sha256:152c64985332bd542d6c7cc3074f6df54dfe23319419438f3897f242d2f8dc0a
```

| Check | Observed result |
| --- | --- |
| API on PostgreSQL 18.7 | `make integration-check` verified HTTP 503 before migration and 200 after, then exercised identity and finance with the restricted login. `go test -count=1 -race ./...`, `make check`, `make contract-check`, `go mod tidy -diff` and `golangci-lint run ./...` passed. |
| UI checks | In the UI checkout, `yarn typecheck`, `yarn lint`, all 30 tests in `yarn test:unit` and 24 Chromium scenarios in `yarn test:e2e` passed. The last command uses a fixture API. |
| [Production UI with the local API](https://github.com/Penny-Labs/pennyos-app#exercise-the-real-api-locally) | `yarn test:paired` passed 51 Chromium scenarios. `yarn test:paired --browser=webkit --grep-invert 'enroll, create and switch'` and the same command with `--browser=firefox` passed 50 each. The excluded journey uses a Chromium virtual passkey. |
| Packaging | The locally built API image passed `make e2e-test`. Both Helm charts passed strict lint and rendering with default and example values. Both packaged successfully. |
| Packaged pair | A local enrollment and MFA login worked with the API and database on an internal Docker network. Applying the same 684 purchases of $1.25 twice left 684 purchases and $855 in spending. After the containers were removed and recreated with the same volume and key, the session, $350 balance, corrected category and review status survived. |
| Published pair | A second run pulled both digests above and used the amd64 API and arm64 UI on loopback. After restoring the database, a fresh MFA sign-in showed the $350 balance, $855 in spending and the reviewed purchase with its corrected category. The restore checks below passed with both the published and local builds. |
| Local backup and restore | Two runs of `make app-backup` created different directories with mode 0700 and dumps with mode 0600. After shutdown, starting PostgreSQL alone made a backup possible without running migrations. Restoring to an empty database kept 684 purchases, 1,368 import rows and the category edit. The previous session, a pending sign-in, a draft upload and its raw data were absent. A fresh sign-in worked with the original authenticator and key. The source records stayed intact. |
| Reports and downloads | A JSON export included all 687 matching transactions after adding a manual purchase and two dividends. Net worth was $650, including $320 in investments. The portfolio statement showed only investments. A 30-account print check spanned three pages with a known subtotal, an unconverted GBP balance and an unknown value. |
| Browser accessibility and network | Automated axe-core WCAG 2.0 and 2.1 A and AA checks covered 36 screen and dialog states at 390 and 1440 CSS pixels. All 72 checks reported no violations or horizontal overflow. There were no page errors or off-site browser requests. The [local browser test](https://github.com/Penny-Labs/pennyos-app/blob/main/tests/local-only.live.ts) also blocks outside HTTP requests during chart and report use. |

### Upgrading saved data

**Compose from schema 6 to 16.** The original API at `d94a2de` and UI at `657fd05` saved three imports. One posted a $10 purchase, one rejected a different column layout and one stopped a 684-row statement at line 502. The current `make app-backup` command backed up the old database before `make app-up` upgraded it. The matching key, session, applied transaction and all three saved imports survived.

At 390 CSS pixels, both failed imports offered updated instructions and could be deleted. The applied purchase remained. A rule tested against the same 684-row statement categorized all rows before applying them. The import review showed $855, and the full list showed $865. After `make app-down` and `make app-up`, all 685 transactions and the separate $350 balance remained. This used an isolated Compose project and a temporary loopback port.

**Database upgrades from schemas 9 and 15.** Two rehearsals used fresh PostgreSQL 18.7 databases populated by the integration suite for each prior version. The checks compared row counts and checksums over all original columns before and after migration. Both ended on clean schema 16.

- **9 to 16** started at `c1c35d3`. All 22 original tables matched, including 71 accounts, 76 sources, 1,746 transactions, 1,751 revisions, 99 imports and 5,293 import rows. Repeating `migrate up` left the ledger clean. Checks also covered the defaults for transaction details, removals, archived accounts, session persistence, plans and rule timestamps.
- **15 to 16** started at `cf32094`. All 23 original tables matched, including 103 accounts, 1,938 transactions, 1,949 revisions, 135 imports, 5,495 import rows and 11 saved plans. No existing transaction became a removed entry.

### Large statement at phone width

Chromium at 390 CSS pixels opened a 6,277,958-byte UTF-16LE file with a byte order mark, pipe delimiters, CRLF line endings, quoted descriptions containing pipes and no transaction ID column. The [mapping and upload workflow](imports.md) sent 48 parts sequentially. The largest request body was 70,995 bytes. An error on line 50,002 blocked the import. Selecting a corrected file left no saved job, transaction or upload part from the failed attempt.

The corrected file held 50,000 purchases of $1.25 and one of $223.45. The browser test classified entries by sign, set a category on the last page of the preview and applied the file twice. The replay reported 50,001 duplicates. The database held 50,001 transactions, 50,001 revisions, one correction and zero raw upload parts. Overview showed $62,723.45 of spending and the independent $350 balance.

At `daf2f0c`, saving the second preview took 5.9 seconds after upload. Applying it took 4.9 seconds. The earlier replay repeatedly scanned the account index, reading over 19 million entries. Across both imports, the revised lookup read 100,026 entries from the index that includes the external ID and none from the account prefix index. These are local PostgreSQL index statistics and timings for this statement. The [regression test](../internal/finance/import_rows_test.go) checks account and source isolation when two records use the same ID.

### Large local histories

A local comparison used 50,000 USD purchases of $1.25 in one bank account and category. Each had a 160-character note and no movement reference. Both versions returned five recent entries and $62,500 of spending. The median sampled peak increase in Go heap allocation per Overview request fell from 110.3 MiB at `abe9b93` to 2.6 MiB at `2e78a1d`. Median time was about 2.1 seconds in both runs.

The comparison sampled `runtime.MemStats.HeapAlloc` every 5 ms after a garbage collection for each of three requests per version. It measures the local Go test process, including response validation. It excludes PostgreSQL, file upload and browser memory. Total allocations over the request were higher than the live peak. The number of distinct categories and movement references still affects memory. See the [streaming coverage tests](../internal/finance/overview_activity_test.go).

A second check at `512491d` added a $223.45 utility expense to 50,000 purchases on one date. The monthly summary returned $62,723.45 of spending, including $223.45 in bills, in 494 bytes of JSON. Exactly one expense met the $100 alert threshold. That response was 220 bytes. These are examples for those inputs.

### Searching and exporting a large period

In a separate Docker trial at 390 CSS pixels, Transactions loaded 50,001 purchases across 26 dates. The first page had 25 entries and the last had one. Searching for the single utility payment left a $223.45 purchase. The filtered JSON export contained just that entry. The full export contained 50,001 distinct descriptions and $62,723.45 of spending.

The API finishes reconciling movements and releases its workspace lock before encoding each record into a buffered response. The UI server forwards the successful JSON stream as the browser reads it. In this trial the list became usable in 2.9 seconds, compared with 3.4 seconds before the change. The [API tests](../internal/finance/cashflow_test.go) check JSON equivalence and interrupted writes. The [UI proxy tests](https://github.com/Penny-Labs/pennyos-app/blob/main/tests/access.spec.ts) check progressive delivery, cancellation and error handling.

The selected period still determines how much data the browser needs for instant filtering, sorting and exports. The trial transferred about 30 MB. Narrow the dates or accounts when reviewing especially large histories. Import review and account activity already request one page at a time.

## Original phase coverage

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

### Earlier schema 8 to 9 upgrade

The upgrade rehearsal started with the schema 8 API at `dbea549`. Running `make integration-check` against a fresh PostgreSQL 18.7 database supplied disposable records. After running the schema 9 API's `migrate up` against the same database, the ledger changed from 8 to 9 and remained clean. Counts and checksums of the complete rows matched before and after in 11 tables. These included 34 users, 45 workspaces, 63 accounts, 65 sources, 58 valuations, 5 position statements, 42 imports, 5,235 import rows, 1,740 transactions, 1,743 revisions and 4 rules.

Use the [upgrade and recovery instructions](deploy-and-test.md) before testing with a database you intend to keep. The integration suite requires its own disposable database.

## Reproduce the original phase checks

The following counts describe the initial phase 1–6 checkpoint on December 21. Use the [current results](#current-builds-for-local-testing) above for the expanded local suite.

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

## Scope and limits

Manual records and mapped statement files supply financial data. There is no bank synchronization, price feed, currency conversion, trading, invitation workflow or tax calculation. Each private workspace has one manager. The first reporting currency is USD. Dates, omitted values, unmatched movements and source coverage remain visible.

These checks demonstrate local behavior on fictional data. They establish neither a production capacity target nor a retention policy for customer data. The next step for a tester is a [private installation and recovery rehearsal](deploy-and-test.md) with their own host, secrets and backups.
