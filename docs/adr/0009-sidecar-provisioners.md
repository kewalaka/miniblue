# External database sidecar provisioners with fail-closed catalog mapping

Miniblue never spawns Docker or Kubernetes containers from Go code. Relational engines such as `mcr.microsoft.com/mssql/azure-sql-db-server` and `postgres` run as external containers managed by Docker Compose profiles or test suites and connect through a Sidecar provisioner seam whose SQL driver adapters live exclusively in `internal/sidecar/`. When no sidecar connection URL is configured in `server.Config`, resource providers wire a no-op adapter; when a sidecar URL is configured, database creation and deletion execute idempotent statements using the exact control-plane `<databaseName>`, return `409 Conflict` if a second logical server claims an existing catalog name on the shared container, and fail closed with `503 ServiceUnavailable` without persisting control-plane state when the sidecar is unreachable.

## Considered options

- **Spawning containers per resource inside Go handlers.** Rejected because calling the Docker daemon from control-plane handlers couples tests to host privileges, leaks orphan containers on crash, and mixes process orchestration into Azure Resource Manager semantics.
- **Prefixing physical catalog names with `<serverName>_<databaseName>`.** Rejected because rewriting catalog names breaks standard `Database=<name>` connection strings in local applications.
- **Best-effort fallback when a configured sidecar is unreachable.** Rejected because persisting a control-plane database resource whose physical catalog was never created causes silent connection failures in local application tests.
