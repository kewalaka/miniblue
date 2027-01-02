# Agent guide

miniblue is a single-binary Go emulator for Azure Resource Manager, Entra ID governance, Azure HTTP Data planes, and optional external SQL and PostgreSQL Sidecar provisioners.

## Architecture rules

- Register every control-plane resource type on `internal/arm.Engine` under `internal/providers/<product>/` with an `arm.Type`, optional `arm.Hooks`, and an `armtest.Sample`.
- Place HTTP Data planes beside their control-plane package under `internal/providers/<product>/` and enforce Entra `dataActions` plus local-auth flags through `internal/providers/dataplaneauth`.
- Place external database clients inside `internal/sidecar/` behind the `sidecar.Provisioner` interface.
- Read environment variables once in `cmd/miniblue/main.go` into `server.Config` and pass explicit configuration structs downward.
- Persist all Emulator state through the single file-backed `store.Store` and check every returned `error` including `azerr.Error`.

## Context pointers

Read the matching source of truth before planning or editing:

- **Domain terms and naming.** Read [GLOSSARY.md](GLOSSARY.md) before naming packages, types, methods, or writing documentation.
- **Go idioms, tests, and prose rules.** Read [CODING_STANDARDS.md](CODING_STANDARDS.md) before editing Go code, tests, comments, commit messages, or Markdown files.
- **Sequenced tasks and acceptance gates.** Read [docs/PLAN.md](docs/PLAN.md) when picking up a task, scoping a pull request, or checking prerequisites.
- **ARM engine, hooks, conformance, and errors.** Read [docs/adr/0001-single-arm-pipeline.md](docs/adr/0001-single-arm-pipeline.md), [docs/adr/0002-strict-unregistered-resource-types.md](docs/adr/0002-strict-unregistered-resource-types.md), [docs/adr/0003-engine-phases-and-hooks.md](docs/adr/0003-engine-phases-and-hooks.md), [docs/adr/0005-type-metadata-and-conformance-suite.md](docs/adr/0005-type-metadata-and-conformance-suite.md), and [docs/adr/0006-synchronous-operations-and-error-taxonomy.md](docs/adr/0006-synchronous-operations-and-error-taxonomy.md) when modifying `internal/arm`, `internal/azerr`, `deployments`, or registering an `arm.Type`.
- **Emulator state and startup wiring.** Read [docs/adr/0004-file-backed-emulator-state.md](docs/adr/0004-file-backed-emulator-state.md) when touching `internal/store`, `cmd/miniblue`, or state persistence.
- **Module layout, Data planes, and CLI.** Read [docs/adr/0007-clean-slate-cutover-and-module-kinds.md](docs/adr/0007-clean-slate-cutover-and-module-kinds.md) when adding a provider package, HTTP Data plane, OIDC/JWKS endpoint, or `scripts/azlocal` change.
- **Entra Directory, Management groups, RBAC, Policy, and Locks.** Read [docs/adr/0008-entra-scope-chain-and-default-enforcement.md](docs/adr/0008-entra-scope-chain-and-default-enforcement.md) when touching `internal/entra`, Microsoft Graph `/v1.0`, IMDS tokens, `ScopeChain`, `authorization`, `policy`, or `dataplaneauth`.
- **SQL and PostgreSQL containers.** Read [docs/adr/0009-sidecar-provisioners.md](docs/adr/0009-sidecar-provisioners.md) when touching `internal/sidecar/`, `sql`, `dbpostgres`, `compose.yaml`, or `tests/integration/`.
- **Per-product Azure wire contracts and scenarios.** Read [docs/specs/index.md](docs/specs/index.md) and open the product's specification page before implementing or changing any Resource provider or Data plane.

## Verification

Complete work only when all applicable checks pass with zero warnings or failures:

1. Run `go test -race ./...` for unit, `armtest` conformance, and HTTP tests.
2. Run `golangci-lint run ./...` and fix every reported issue.
3. When touching a Resource provider covered by Terraform acceptance fixtures, run `tests/terraform/azurerm/run.sh <suite>` against a fresh server state file.
4. When touching `internal/sidecar/` or database Resource providers, run `cd tests/integration && go test -race ./...`.
