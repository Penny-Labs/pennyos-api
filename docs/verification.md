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
| `yarn test:paired` | 10 Chromium and API scenarios passed with the built server and PostgreSQL. A second user in the same browser could not reopen a saved report in either tab. Direct access returned 403. |
| `tests/restore.paired.ts` in the paired suite | A separate database restored with `pg_dump` and `pg_restore` required a fresh login. Original MFA, ownership, $900.50 balance, $30.00 spending and encrypted fixture access worked. After revocation the fixture read returned 404. |
| `bash chart/tests/render.sh` and `bash chart/tests/kind-smoke.sh` | The UI chart rendered and packaged. Chromium reached the pair through Envoy Gateway, enrolled, signed in with MFA, imported a file, reloaded and signed out. The UI detected an API outage and recovery. Upgrade, rollback and uninstall passed. |
| `./scripts/local-app.sh up`, `down` and `up` in the API checkout | Only the UI port was published on loopback. After removing and recreating the containers, the same authenticator unlocked the original workspace, imported activity and reported balance. |

## Independent examples and accessibility

- The [sample CSV](examples/checking.csv) has four unique external IDs. $5,200.00 less $2,300.00 rent and $150.50 groceries leaves $2,749.50. The $500.00 transfer is unmatched and contributes nothing to income or spending. A separate $1,250.50 statement balance remains unchanged.
- The authenticated overview fixture has $86,400.00 of assets and $26,400.00 of debt, giving $60,000.00 net worth. Investment accounts are already part of those assets. The complete April 1 balance was $54,000.00. The incomplete April 15 observation is a gap. April 30 shows a $6,000.00 increase from the first complete date.
- Separate examples cover a $100.00 card purchase followed by repayment, a $500.00 internal transfer, unknown sale basis and an amount of $9,007,199,254,740,993.45. See [finance tests](../internal/finance) and the [browser scenarios](https://github.com/Penny-Labs/pennyos-app/tree/main/tests).
- Chromium checked overflow at 320, 390, 768 and 1440 CSS pixels. Keyboard checks included workspace selection, toggles, forms, financial links, supporting records and the table alternative to history. The navigation exposed one current page. A separate axe-core 4.14.1 scan of 13 screen states at 390 and 1440 pixels reported no violations. Passkey checks used a virtual Chromium authenticator. Physical passkeys, a human screen-reader session and other browser engines remain unverified.

## Import review and chart checks

For the schema 8 update, the UI suite passed 20 fixture tests and 18 paired scenarios. Run `yarn test:unit` in the UI checkout to check the amount calculations, statement ordering, missing prices and classification choices separately. The [import guide](imports.md) describes the PostgreSQL tests for review, deletion and rule matching.

These additional checks used disposable workspaces and the production builds.

- **Upgrade and recovery.** The schema 6 importer saved a rejected header, a rejected 501-row file, a pending transfer and an applied purchase. After migration to schema 7, a 684-row file was applied. On schema 8, removing both failed imports survived a reload. The older preview accepted a correction and applied successfully. The applied purchases were editable and their import history stayed protected. The 684 purchases at $2.35 plus the original $4.20 purchase produced $1,611.60 of spending. The transfer stayed separate.
- **Categorization.** A second 684-row statement contained 76 transfers and 608 purchases. Two tested rules classified the transfers as savings and the purchases as dining. The result was $1,915.20 of spending at $3.15 per purchase, with no transactions left unclassified. Repeat imports preserved manual edits.
- **Chart interaction.** Selecting a column and selecting a date in the table both opened the corresponding activity. A corrected statement supplied the latest price for that date. A missing holding left a gap. A change from $9,007,199,254,740,993.45 to $9,007,199,254,740,993.46 remained visible as one cent.

## Scope of this checkpoint

Manual records and mapped statement files supply financial data. There is no bank synchronization, price feed, currency conversion, trading, invitation workflow or tax calculation. Each private workspace has one manager. The first reporting currency is USD. Dates, omitted values, unmatched movements and source coverage remain visible.

These checks demonstrate local behavior on fictional data. They establish neither a production capacity target nor a retention policy for customer data. The next step for a tester is a [private installation and recovery rehearsal](deploy-and-test.md) with their own host, secrets and backups.
