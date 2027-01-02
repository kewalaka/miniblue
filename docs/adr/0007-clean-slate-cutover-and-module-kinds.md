# Clean-slate cutover, three module kinds, and native Azure CLI wrapper

Miniblue deletes all legacy chi control-plane handlers, strangler shims, host Docker container runners, non-Azure custom HTTP routes, and the 3,945-line Go `cmd/azlocal` client in one cutover rather than migrating incrementally or quarantining legacy packages. Every product folder under `internal/providers/` separates up to three module kinds, namely a Resource provider registered on `internal/arm`, an in-process HTTP Data plane that speaks a real Azure wire protocol, and a Sidecar provisioner whose live database adapter lives in `internal/sidecar/`. A 35-line `scripts/azlocal` shell wrapper configures an isolated Azure CLI profile from `GET /_miniblue/cloud.json` and executes the native `az` binary over Transport Layer Security.

## Considered options

- **Incremental strangler migration.** Rejected because keeping legacy chi handlers alongside `internal/arm` requires `casemirror.go`, `legacy_arm_routes.txt`, 24 resource-group cleaners, error-discarding `store.Store` methods, and suppressed `errcheck` lint rules that smaller coding agents copy as precedent.
- **Quarantine directory for legacy packages.** Rejected because Git history and `docs/specs/` already preserve prior resource schemas and status codes without carrying retired patterns on `main`.
- **Custom Go `cmd/azlocal` binary.** Rejected because maintaining a parallel command-line client duplicates native `az`, Bicep, and Microsoft Authentication Library support once `miniblue` signs OpenID Connect tokens with an ephemeral RSA keypair and serves a JSON Web Key Set.

## Consequences

- Unmigrated leaf resource providers leave `main` until re-added cleanly on `internal/arm` with mandatory `armtest` conformance samples, while all six `acceptance-azurerm.yml` Terraform fixtures pass across the cutover.
- `golangci-lint` enforces `errcheck` across the entire repository and `depguard` blocks `os.Getenv`, `os.LookupEnv`, and `os/exec` inside `internal/arm` and `internal/providers/`, plus SQL driver imports outside `internal/sidecar/`.
