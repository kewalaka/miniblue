# Implementation plan

This plan sequences the cleanup and expansion of miniblue into agent-sized pull requests. Every task states its prerequisites, reference documents, scope, and binary completion criteria. Complete a task only when every completion criterion passes.

## Phase overview

| Phase | Goal | Tasks |
|---|---|---|
| Phase 0 | Clean and merge Pull Request 37, then rename the module to `github.com/kewalaka/miniblue` | `0.1`, `0.2` |
| Phase 1 | Collapse `store.Store` to one file-backed implementation, complete `internal/arm`, cut over all Resource providers cleanly, replace `cmd/azlocal`, and turn on mechanical lint gates | `1.1` through `1.5` |
| Phase 2 | Build the Entra Directory, dynamic Scope chain, and default governance across control plane and Data planes | `2.1` through `2.4` |
| Phase 3 | Add Landing Zone observability, budget, and Hub-and-Spoke network Resource providers | `3.1` through `3.3` |
| Phase 4 | Add SQL and PostgreSQL Sidecar provisioners with isolated container integration tests | `4.1` through `4.3` |
| Phase 5 | Next-phase backlog after Phase 0 through Phase 4 are complete | `5.1`, `5.2` |

## Phase 0: Pull Request 37 and module identity

### Task 0.1: Clean and merge Pull Request 37

**Prerequisites.** Foundation documentation pull request merged to `main`.

**References.** `CODING_STANDARDS.md`, [docs/specs/storage.md](specs/storage.md).

**Scope.** Rebase `origin/pr-37` onto `main` and resolve five coding-standards defects before merging:

1. Delete the legacy three-segment `/table/{account}/{table}` routes and unused `Entity` struct in `internal/services/table` so only the OData v3 wire routes remain.
2. Remove the dead `accountName == "devstoreaccount1"` branch in `internal/services/table/handler.go` that sits after `ResolveAccountKey`.
3. Decode JSON entity bodies with `json.NewDecoder` and `UseNumber` in `internal/services/table` so 64-bit integer properties preserve precision across `Int64` comparisons and round-trips.
4. Remove direct `os.Getenv` reads from `internal/services/storageauth/keys.go` and inject account keys from server configuration.
5. Check every returned error in the touched `blob`, `table`, and `storageauth` packages.

**Completion criteria.** `go test -race ./internal/services/blob/... ./internal/services/table/... ./internal/services/storageauth/... ./tests/...` passes, `golangci-lint run` reports zero issues including `errcheck` on all touched files, `tests/terraform/azurerm/run.sh storage` passes, and Pull Request 37 is merged into `main`.

### Task 0.2: Rename module and repository identity to `kewalaka/miniblue`

**Prerequisites.** Task `0.1`.

**References.** `CODING_STANDARDS.md`.

**Scope.** Rename the Go module path in `go.mod` and all Go imports from `github.com/moabukar/miniblue` to `github.com/kewalaka/miniblue`. Migrate the documentation site from MkDocs at `website/mkdocs.yml` to Zensical at `website/zensical.toml`, hosted at `miniblue.kewalaka.nz`. Update repository links, container image references, and edit URIs in `.github/workflows/`, `Dockerfile`, `Makefile`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, and `website/`.

**Completion criteria.** `rg "moabukar"` returns zero matches outside upstream attribution in `LICENSE` and `README.md` and this task description, `zensical build --clean --strict` passes in `website/`, `go build ./...` and `go test -race ./...` pass, and `golangci-lint run ./...` exits zero.

## Phase 1: Clean-slate cutover and mechanical guardrails

### Task 1.1: Single file-backed Emulator state and startup configuration

**Prerequisites.** Task `0.2`.

**References.** [ADR-0004](adr/0004-file-backed-emulator-state.md), `CODING_STANDARDS.md`.

**Scope.** Collapse `internal/store` into one concrete file-backed `store.Store` opened via `store.Open` with a file path:

1. Delete `internal/store/postgres.go`, `internal/store/memory.go`, `internal/store/backend.go`, `internal/store/factory.go`, `internal/store/storetest/`, `StartAutoSave`, and the error-discarding `Get`, `Set`, `Delete`, `ListByPrefix`, and `DeleteByPrefix` methods together with their `internal/services/*` callers or adapters as needed to compile cleanly. Remove `github.com/lib/pq` from root `go.mod` if nothing else imports it.
2. Persist mutations synchronously inside `Store` under the write mutex by writing a sibling `.tmp` file in the same directory and calling `os.Rename`. Enforce `SchemaVersion` mismatch errors that name the state file path.
3. Parse environment variables once in `cmd/miniblue/main.go` into an explicit `server.Config` struct. Default `StatePath` to `~/.miniblue/state.json` locally and `/data/state.json` in `Dockerfile`. Update `tests/terraform/azurerm/run.sh` to pass `$work/state.json` and update Go tests to pass `filepath.Join` on `t.TempDir()`.
4. Remove `DATABASE_URL`, `PERSISTENCE`, `MINIBLUE_SAVE_INTERVAL`, `SERVICES`, and `runInitHooks`. Make self-signed TLS certificate generation in `internal/server/tls.go` write via `.tmp` plus `os.Rename` and return any error.

**Completion criteria.** `internal/store` exports only one `Store` implementation with `Lookup`, `Put`, `Remove`, `Scan`, `RemovePrefix`, and `Clear` returning `error`, `rg "DATABASE_URL|PERSISTENCE|MINIBLUE_SAVE_INTERVAL|StartAutoSave|runInitHooks"` returns zero matches in Go and workflow files, atomic crash-safety unit tests pass under `go test -race ./internal/store/... ./internal/server/... ./cmd/...`, and `Dockerfile` builds cleanly.

### Task 1.2: Complete `internal/arm` core engine, `azerr`, and `armtest`

**Prerequisites.** Task `1.1`.

**References.** [ADR-0001](adr/0001-single-arm-pipeline.md), [ADR-0002](adr/0002-strict-unregistered-resource-types.md), [ADR-0003](adr/0003-engine-phases-and-hooks.md), [ADR-0005](adr/0005-type-metadata-and-conformance-suite.md), [ADR-0006](adr/0006-synchronous-operations-and-error-taxonomy.md), [docs/specs/cross-cutting.md](specs/cross-cutting.md), [docs/specs/deployments.md](specs/deployments.md).

**Scope.** Complete the control-plane engine and conformance runner before migrating Resource providers:

1. Split `Engine` into transport-only `ServeHTTP` plus transport-independent `Resolve` and `Do`. Add `Hooks` with `Validate`, `Defaults`, and `After` running under the write mutex, `PatchMode`, `Provisioned`, `Actions` for synchronous `POST` sub-paths, `List` overrides, `ScopeExists`, `Authorizer`, `PolicyEvaluator`, and `LockChecker` interfaces.
2. Validate `api-version` against `YYYY-MM-DD` with an optional suffix instead of exact list matching. Emit `X-Go-Azure-Sdk-Skip-Polling-Delay: true` on all `200`, `201`, and `204` responses, and omit `Azure-AsyncOperation` and `Location`.
3. Consolidate `internal/azerr` into a single `azerr.Error` type implementing `error` with `Code`, `Message`, `Target`, `Details`, and HTTP `Status`, deleting duplicate error constructors inside `internal/arm`. Update stale strangler comments in `internal/arm/id.go`.
4. Add shared helpers `arm.DefaultIdentity`, `arm.CheckName`, and `arm.ChildID`.
5. Build `internal/arm/armtest` with `Sample`, `Run`, and `Coverage` checking create, read, idempotent update, patch mode, list at parent and subscription scopes, child cascade, resource-group cascade, invalid `api-version`, and invalid name or payload.
6. Implement `Microsoft.Resources/deployments` at tenant, Management group, subscription, and resource-group scopes with `validate`, `cancel`, `exportTemplate`, `HEAD`, `operations`, `reference`, and in-process `Engine.Do` dispatch.

**Completion criteria.** `go test -race ./internal/arm/... ./internal/azerr/...` passes, `armtest` exercises every phase from [ADR-0003](adr/0003-engine-phases-and-hooks.md) and [ADR-0005](adr/0005-type-metadata-and-conformance-suite.md), and deployment tests pass at all four scopes without loopback HTTP calls.

### Task 1.3: Native `az` OIDC/JWKS support, `scripts/azlocal`, and dead-package removal

**Prerequisites.** Task `1.1`.

**References.** [ADR-0007](adr/0007-clean-slate-cutover-and-module-kinds.md), [docs/specs/client-suites.md](specs/client-suites.md).

**Scope.** Replace the custom CLI and out-of-scope host execution packages:

1. Upgrade OIDC discovery and token issuance to generate or persist an ephemeral RSA-2048 signing key, sign tokens with `RS256` and `kid`, and serve the matching public key set at `GET /{tenantId}/discovery/v2.0/keys` and `GET /common/discovery/v2.0/keys`.
2. Serve `GET /_miniblue/cloud.json` describing the active HTTP or HTTPS endpoints for `az cloud register`.
3. Add `scripts/azlocal`, a POSIX shell script under 50 lines that exports `AZURE_CONFIG_DIR` and `REQUESTS_CA_BUNDLE`, registers the local cloud if absent, logs in with the bootstrap Service principal, and execs `az "$@"`.
4. Delete `cmd/azlocal`, `pkg/minibluetest`, `internal/services/functions`, host Docker and `k3s` container execution in `vm`, `aks`, and `aci`, `.github/workflows/aks-e2e.yml`, and unverified non-Go `examples/` directories that have no Continuous Integration job.

**Completion criteria.** `cmd/azlocal` and `pkg/minibluetest` no longer exist, `go build ./cmd/miniblue ./cmd/healthcheck` succeeds, unit tests verify `RS256` token signature verification against `/{tenantId}/discovery/v2.0/keys`, and running `scripts/azlocal cloud show` against a local server succeeds when `az` is installed.

### Task 1.4: Clean-slate Resource provider and Data plane cutover

**Prerequisites.** Task `1.2` and Task `1.3`.

**References.** [ADR-0001](adr/0001-single-arm-pipeline.md), [ADR-0002](adr/0002-strict-unregistered-resource-types.md), [ADR-0005](adr/0005-type-metadata-and-conformance-suite.md), [ADR-0007](adr/0007-clean-slate-cutover-and-module-kinds.md), and the matching pages in [docs/specs/index.md](specs/index.md).

**Scope.** Replace `internal/services/*` and all strangler routing with `internal/providers/<product>/`:

1. Delete `internal/server/casemirror.go`, `internal/server/guard.go`, `internal/server/legacy_arm_routes.txt`, `rgCleaners`, all legacy chi ARM handlers under `internal/services/`, and custom non-Azure data-plane aliases `/cosmosdb/*`, `/servicebus/*`, and `/keyvault/{vault}/*`.
2. Register clean `arm.Type` definitions, `Hooks`, provider-level `POST` actions such as `checkNameAvailability`, and `armtest.Sample` entries under `internal/providers/` for the core platform and every `acceptance-azurerm.yml` fixture: `resources` including `resourceGroups`, `subscriptions`, `locations`, and `providers`, `policy` for `policyDefinitions`, `authorization` for `roleDefinitions` and `roleAssignments`, `managedidentity` for `userAssignedIdentities` and `federatedIdentityCredentials`, `storage` including `storageAccounts`, `blobServices`, `containers`, `queueServices`, `queues`, `tableServices`, `tables`, `managementPolicies`, `listKeys`, `regenerateKey`, `listAccountSas`, and `listServiceSas`, `keyvault` including `vaults`, `accessPolicies`, `secrets`, `deletedVaults`, and `purge`, `network` including `virtualNetworks`, `subnets`, `networkSecurityGroups`, `securityRules`, `publicIPAddresses`, and `networkInterfaces`, `compute` including `virtualMachines`, `extensions`, `disks`, and static SKU/image catalogs, `appconfig` for `configurationStores`, `acr` for `registries`, and `eventgrid` for `topics` and `eventSubscriptions`.
3. Move the five HTTP Data planes beside their Resource providers under `internal/providers/{storage,keyvault,appconfig,acr,eventgrid}/`, reading parent resource configuration through `arm.Reader` and checking every returned `store.Store` error.
4. Route every `/subscriptions/*` and `/providers/*` request not matched by an explicit provider-level route directly to `arm.Engine`, returning `404 InvalidResourceType` for unregistered types.

**Completion criteria.** `internal/services/` is deleted, `internal/providers/` holds every Resource provider and Data plane, `go test -race ./...` passes, and all six `tests/terraform/azurerm/run.sh` suites `core`, `network`, `storage`, `compute`, `keyvault`, and `identity-rbac` pass end to end.

### Task 1.5: Enable mechanical Continuous Integration gates and client smoke suites

**Prerequisites.** Task `1.4`.

**References.** [ADR-0005](adr/0005-type-metadata-and-conformance-suite.md), [ADR-0007](adr/0007-clean-slate-cutover-and-module-kinds.md), [docs/specs/client-suites.md](specs/client-suites.md), `CODING_STANDARDS.md`.

**Scope.** Lock the cleaned architecture with automated checks:

1. Enable `errcheck` across the entire repository in `.golangci.yml` with zero directory exclusions.
2. Add `depguard` rules in `.golangci.yml` that forbid `os/exec` and `database/sql` plus SQL drivers inside `internal/arm` and `internal/providers/`, and add a `forbidigo` rule forbidding `os.Getenv` and `os.LookupEnv` outside `cmd/` and test packages.
3. Add `tests/arm_conformance_test.go` calling `armtest.Run` and `armtest.Coverage` across the full production `arm.Registry`, failing whenever a registered `arm.Type` lacks a `Sample`.
4. Add `tests/sdk/go` in its own `go.mod` exercising `azidentity` plus `armresources` and `azblob` against a live test server, and add a Continuous Integration step running `scripts/azlocal` smoke commands.

**Completion criteria.** `golangci-lint run ./...` exits zero with `errcheck`, `depguard`, and `forbidigo` active, `go test -race ./...` passes including `TestARMConformance`, `cd tests/sdk/go && go test -race ./...` passes, and `.github/workflows/ci.yml` enforces all four checks on every pull request.

## Phase 2: Entra Directory, Scope chain, and default governance

### Task 2.1: Management groups, subscription vending, and `ScopeChain`

**Prerequisites.** Task `1.5`.

**References.** [ADR-0008](adr/0008-entra-scope-chain-and-default-enforcement.md), [docs/specs/management-groups.md](specs/management-groups.md), [docs/specs/subscriptions-providers.md](specs/subscriptions-providers.md).

**Scope.** Model the full Azure management hierarchy above resource groups:

1. Seed the root Management group named after the tenant ID `00000000-0000-0000-0000-000000000001` with display name `Tenant Root Group`, and place the default subscription `00000000-0000-0000-0000-000000000000` under it.
2. Implement `Microsoft.Management/managementGroups`, child `subscriptions` associations that move a subscription atomically between groups, `settings/default`, `descendants`, `POST /providers/Microsoft.Management/getEntities`, and `checkNameAvailability`, rejecting cycles and non-empty deletes.
3. Implement dynamic multi-subscription creation and listing via `Microsoft.Subscription/aliases` and `/subscriptions`, placing newly created subscriptions under `Tenant Root Group` until re-parented.
4. Implement `ScopeChain` over `arm.Reader` to resolve any resource, resource-group, subscription, or Management-group ID upward through its dynamic Management-group ancestors to `/` while keeping `arm.ID.Parent` pure and syntactic.

**Completion criteria.** Scenarios `G2-T1` through `G2-T32` in [docs/specs/management-groups.md](specs/management-groups.md) pass, `armtest.Coverage` passes, and `ScopeChain` unit tests verify multi-level Management-group reparenting and cycle rejection.

### Task 2.2: Entra Directory, Microsoft Graph `/v1.0`, and IMDS tokens

**Prerequisites.** Task `2.1`.

**References.** [ADR-0008](adr/0008-entra-scope-chain-and-default-enforcement.md), `GLOSSARY.md`.

**Scope.** Build `internal/entra` for local identity, Terraform `hashicorp/azuread`, and workload credentials:

1. Model `Users`, `Groups` with transitive `members` and cycle detection, `Applications` keyed by object `id` and client `appId` with password credentials and federated identity credentials, `ServicePrincipals` keyed by object `id` referencing `appId` with distinct GUIDs, and `appRoleAssignments`.
2. Serve Microsoft Graph `/v1.0` endpoints `/v1.0/organization`, `/v1.0/domains`, `/v1.0/me`, `/v1.0/users`, `/v1.0/groups` including `members/$ref` and `checkMemberGroups`, `/v1.0/applications` including `addPassword` and `removePassword`, `/v1.0/servicePrincipals`, and `/v1.0/directoryObjects/getByIds` with `$filter` on `displayName`, `appId`, `userPrincipalName`, and `mailNickname`.
3. Seed the bootstrap `miniblue` Application and Service principal `00000000-0000-0000-0000-000000000002` on empty startup, issue real `oid`, `appid`, `tid`, `aud`, `roles`, and transitive `groups` claims from OIDC token endpoints, and wire System-Assigned and User-Assigned Managed Identity creation in `internal/arm` to register real Service principals in `internal/entra` and issue tokens via `GET /metadata/identity/oauth2/token`.
4. Add `MINIBLUE_AUTH_MODE` to `server.Config` defaulting to `enforced` and supporting `permissive`.

**Completion criteria.** `go test -race ./internal/entra/...` passes, a new `tests/terraform/azuread` acceptance fixture creating an Application, Service principal, Group, group membership, and `azurerm_role_assignment` applies and refreshes with zero drift, and `DefaultAzureCredential` via IMDS resolves valid `RS256` tokens for both system-assigned and user-assigned identities.

### Task 2.3: Control-plane RBAC, Policy initiatives, Policy exemptions, and Resource locks

**Prerequisites.** Task `2.2`.

**References.** [ADR-0003](adr/0003-engine-phases-and-hooks.md), [ADR-0008](adr/0008-entra-scope-chain-and-default-enforcement.md), [docs/specs/authorization.md](specs/authorization.md).

**Scope.** Enforce Azure governance across `internal/arm` by default:

1. Seed accurate built-in `roleDefinitions` including `Owner`, `Contributor` with `Microsoft.Authorization/*/Write`, `Microsoft.Authorization/*/Delete`, and `Microsoft.Blueprint/*/Write` in `notActions`, `Reader`, `User Access Administrator`, `Network Contributor`, `Key Vault Secrets User`, `Key Vault Secrets Officer`, `Key Vault Crypto User`, `Storage Blob Data Reader`, `Storage Blob Data Contributor`, `Storage Queue Data Contributor`, `Storage Table Data Contributor`, and `App Configuration Data Owner`.
2. Implement `arm.Authorizer` walking `ScopeChain` and transitive Entra group memberships, evaluating `actions` minus `notActions`, seeding root `Owner` for the bootstrap Service principal `00000000-0000-0000-0000-000000000002`, and returning `403 AuthorizationFailed` when unauthorized in `enforced` mode.
3. Register `policyDefinitions` at tenant, Management-group, and subscription scopes, plus `policySetDefinitions`, `policyAssignments` with `notScopes` and `enforcementMode`, and `policyExemptions` with `expiresOn`. Compile policy rules on write and evaluate inherited `deny`, `audit`, `append`, and `modify` effects during `Engine.Do`, returning `403 RequestDisallowedByPolicy` with assignment and definition identifiers in `details` and rejecting unsupported conditions with `400 UnsupportedPolicyRule`.
4. Register `Microsoft.Authorization/locks` at subscription, resource-group, and resource scopes and implement `LockChecker` blocking `DELETE` under `CanNotDelete` and blocking `PUT`, `PATCH`, `POST`, and `DELETE` under `ReadOnly` with `409 ScopeLocked`.

**Completion criteria.** All existing unit and Terraform acceptance suites pass with `MINIBLUE_AUTH_MODE=enforced` using the bootstrap Service principal, negative tests verify `Contributor` cannot create `roleAssignments`, Management-group `deny` Policy initiatives block non-compliant resources unless covered by an active `policyExemption` or `notScopes`, `append`/`modify` policies mutate stored payloads deterministically, and `CanNotDelete` plus `ReadOnly` locks block mutations across child resources.

### Task 2.4: Data-plane Entra `dataActions` and local-auth governance

**Prerequisites.** Task `2.3`.

**References.** [ADR-0007](adr/0007-clean-slate-cutover-and-module-kinds.md), [ADR-0008](adr/0008-entra-scope-chain-and-default-enforcement.md).

**Scope.** Share one data-plane authorization module across `storage`, `keyvault`, and `appconfig`:

1. Build `internal/providers/dataplaneauth` resolving the parent control-plane resource via `arm.Reader`, inspecting `Bearer` tokens via `internal/entra`, and evaluating `dataActions` minus `notDataActions` along `ScopeChain`.
2. Enforce `allowSharedKeyAccess: false` and `defaultToOAuthAuthentication` on Storage Blob, Queue, and Table Data planes, returning `403 KeyBasedAuthenticationNotPermitted` when SharedKey or Account SAS is presented on a locked-down account while accepting Entra `Bearer` tokens with matching `Microsoft.Storage/storageAccounts/{blobServices,queueServices,tableServices}/*` `dataActions`.
3. Enforce `enableRbacAuthorization: true` versus vault `accessPolicies` and `publicNetworkAccess: "Disabled"` on Key Vault secrets, keys, and certificates.
4. Enforce `disableLocalAuth: true` and `Microsoft.AppConfiguration/configurationStores/keyValues/*` `dataActions` on App Configuration `/kv` routes.

**Completion criteria.** Unit and Go SDK tests verify that Managed Identity and Service principal tokens with `Storage Blob Data Reader` can read blobs and fail with `403 AuthorizationPermissionMismatch` on writes, `Key Vault Secrets User` reads secrets on RBAC vaults while `Contributor` without data-plane roles is denied, and SharedKey plus Access Key requests fail when local auth is disabled by policy or resource properties.

## Phase 3: Landing Zone control-plane expansion

### Task 3.1: Observability and budget Resource providers

**Prerequisites.** Task `2.3`.

**References.** [docs/specs/log-analytics.md](specs/log-analytics.md), [docs/specs/insights.md](specs/insights.md), [ADR-0005](adr/0005-type-metadata-and-conformance-suite.md).

**Scope.** Register Landing Zone monitoring and cost-governance types on `internal/arm`:

1. Implement `Microsoft.OperationalInsights/workspaces` with `customerId` GUID generation, `tables`, `storageInsightConfigs`, `linkedServices`, and `listKeys` / `sharedKeys` actions under `internal/providers/operationalinsights`.
2. Implement `Microsoft.Insights/components`, `Microsoft.Insights/actionGroups`, and extension resource `Microsoft.Insights/diagnosticSettings` attachable to subscriptions and any resource scope under `internal/providers/insights`.
3. Implement `Microsoft.Consumption/budgets` at Management-group, subscription, and resource-group scopes under `internal/providers/consumption`.

**Completion criteria.** `armtest.Coverage` passes for every new type, all T1 and T2 scenarios in [docs/specs/log-analytics.md](specs/log-analytics.md) and [docs/specs/insights.md](specs/insights.md) pass, and `diagnosticSettings` round-trip cleanly on subscriptions, Key Vaults, Virtual Networks, and Log Analytics workspaces.

### Task 3.2: Hub-and-Spoke connectivity and Private Link Resource providers

**Prerequisites.** Task `2.3`.

**References.** [docs/specs/virtual-network.md](specs/virtual-network.md), [ADR-0005](adr/0005-type-metadata-and-conformance-suite.md).

**Scope.** Expand `internal/providers/network` and add control-plane search support for AI Landing Zones:

1. Implement `Microsoft.Network/virtualNetworks/virtualNetworkPeerings` with peer existence checks and `peeringState: "Connected"` synthesis when reciprocal peerings exist.
2. Implement `Microsoft.Network/routeTables` and child `routes`, plus subnet `routeTable` references.
3. Implement `Microsoft.Network/privateEndpoints`, `privateDnsZoneGroups`, and `privateLinkServiceConnections` updating target resource `privateEndpointConnections` arrays on Storage, Key Vault, App Configuration, SQL, and PostgreSQL resources.
4. Implement `Microsoft.Network/privateDnsZones`, `virtualNetworkLinks`, and `A`, `AAAA`, `CNAME`, `TXT`, `MX`, `PTR`, `SRV`, and `SOA` record sets under `internal/providers/privatedns`.
5. Implement `Microsoft.Network/firewallPolicies`, `ruleCollectionGroups`, `azureFirewalls`, and `bastionHosts` control-plane types.
6. Implement `Microsoft.Search/searchServices` control-plane CRUD plus `listAdminKeys` and `listQueryKeys` actions under `internal/providers/search`.

**Completion criteria.** `armtest.Coverage` passes for all registered types, `virtualNetworkPeerings` and `privateEndpoints` cross-resource state tests pass under `go test -race ./...`, and `golangci-lint run ./...` exits zero.

### Task 3.3: Landing Zone Terraform acceptance fixture

**Prerequisites.** Task `2.4`, Task `3.1`, and Task `3.2`.

**References.** [ADR-0008](adr/0008-entra-scope-chain-and-default-enforcement.md).

**Scope.** Add `tests/terraform/azurerm/landing-zone` exercising a multi-subscription Landing Zone topology in one `terraform apply`, `terraform plan -detailed-exitcode`, and `terraform destroy` cycle:

1. Provision a Management group hierarchy with `Platform`, `Connectivity`, `LandingZones`, and `Corp` groups and associate subscriptions.
2. Assign a `Policy initiative` requiring tags, disabling Storage SharedKey, and denying public network access on Key Vault, plus a scoped `Policy exemption` on a sandbox resource group.
3. Provision a Hub Virtual Network with `azureFirewalls`, `routeTables`, `privateDnsZones`, and Log Analytics `diagnosticSettings`, peered to a Spoke Virtual Network hosting a Private Endpoint to Key Vault and Storage protected by a `CanNotDelete` lock, then verify lock removal and clean destroy.
4. Authenticate a second provider alias as a least-privilege Entra Service principal scoped only to the Spoke subscription and assert that cross-subscription writes are rejected with `403 AuthorizationFailed`.

**Completion criteria.** `tests/terraform/azurerm/run.sh landing-zone` passes apply, zero-drift re-plan, negative policy and RBAC assertions, and clean destroy in Continuous Integration.

## Phase 4: Database Sidecar provisioners

### Task 4.1: `internal/sidecar` seam, Docker Compose profiles, and isolated integration module

**Prerequisites.** Task `1.5`.

**References.** [ADR-0009](adr/0009-sidecar-provisioners.md), `CODING_STANDARDS.md`.

**Scope.** Lay the external database container foundation without bloating the root module:

1. Create `internal/sidecar` defining the `Provisioner` interface with `EnsureDatabase`, `DropDatabase`, and `Ping`, plus `NoopProvisioner`.
2. Add `MINIBLUE_SQL_SIDECAR_URL` and `MINIBLUE_POSTGRES_SIDECAR_URL` to `server.Config`, wiring `NoopProvisioner` when unset.
3. Add opt-in `sql` and `postgres` profiles in `compose.yaml` using `mcr.microsoft.com/mssql/azure-sql-db-server:latest` and `postgres:18-alpine` on explicit non-conflicting host ports with healthchecks.
4. Create an isolated `tests/integration/go.mod` holding `testcontainers-go` and database client drivers for opt-in container integration jobs, keeping `testcontainers-go` out of root `go.mod`.

**Completion criteria.** Root `go.mod` has zero `testcontainers-go` dependencies, `depguard` confirms SQL drivers cannot be imported outside `internal/sidecar` and `cmd/miniblue`, `compose.yaml` validates with `docker compose config`, and `go test -race ./internal/sidecar/...` passes.

### Task 4.2: Azure SQL Resource provider and `mssql` Sidecar provisioner

**Prerequisites.** Task `4.1`.

**References.** [ADR-0009](adr/0009-sidecar-provisioners.md), [docs/specs/sql.md](specs/sql.md).

**Scope.** Implement `Microsoft.Sql` control plane and real SQL catalog provisioning:

1. Implement `internal/providers/sql` registering `Microsoft.Sql/servers`, `databases`, `firewallRules`, `administrators`, and `azureADOnlyAuthentications`, synthesizing `fullyQualifiedDomainName` from the configured SQL sidecar host when set or `{server}.database.windows.net` when unset.
2. Implement `internal/sidecar/mssql` using `github.com/microsoft/go-mssqldb` to execute `CREATE DATABASE [<databaseName>]` on `PUT` and `ALTER DATABASE [<databaseName>] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE [<databaseName>]` on `DELETE` and server cascade delete.
3. Enforce exact `<databaseName>` uniqueness across logical servers sharing one SQL container by tracking active sidecar catalog owners in `store.Store` and returning `409 Conflict` on collision, and return `503 ServiceUnavailable` when `MINIBLUE_SQL_SIDECAR_URL` is set and unreachable.
4. Add `tests/integration/sql_sidecar_test.go` starting `mcr.microsoft.com/mssql/azure-sql-db-server:latest`, provisioning `Microsoft.Sql/servers/databases` via ARM, and running DDL, JSON, and `VECTOR` queries over TDS against `<databaseName>`, then asserting `DELETE` drops the catalog.

**Completion criteria.** Scenarios `G2-T70` through `G2-T90` in [docs/specs/sql.md](specs/sql.md) and `armtest.Coverage` pass in unit tests without Docker, fail-closed `503` and `409` catalog collision unit tests pass, and `cd tests/integration && go test -race -run TestSQLSidecar ./...` passes in Continuous Integration on `linux/amd64`.

### Task 4.3: PostgreSQL Flexible Server Resource provider and `postgres` Sidecar provisioner

**Prerequisites.** Task `4.1`.

**References.** [ADR-0009](adr/0009-sidecar-provisioners.md).

**Scope.** Implement `Microsoft.DBforPostgreSQL/flexibleServers` and real PostgreSQL catalog provisioning:

1. Implement `internal/providers/dbpostgres` registering `Microsoft.DBforPostgreSQL/flexibleServers`, `databases`, `firewallRules`, and `configurations` with Entra administrator properties and `fullyQualifiedDomainName` synthesis.
2. Implement `internal/sidecar/postgres` using `github.com/jackc/pgx/v5/stdlib` to execute `CREATE DATABASE "<databaseName>"` and `DROP DATABASE IF EXISTS "<databaseName>" WITH (FORCE)` on `PUT`, `DELETE`, and parent server cascade delete.
3. Enforce exact `<databaseName>` cross-server `409 Conflict` collision checks and fail-closed `503 ServiceUnavailable` errors when `MINIBLUE_POSTGRES_SIDECAR_URL` is set and unreachable.
4. Add `tests/integration/postgres_sidecar_test.go` provisioning a Flexible Server and database via ARM and running SQL queries directly against the provisioned `<databaseName>` catalog.

**Completion criteria.** `armtest.Coverage` and unit tests pass without Docker, fail-closed `503` and `409` collision unit tests pass, and `cd tests/integration && go test -race -run TestPostgresSidecar ./...` passes in Continuous Integration.

## Phase 5: Next-phase backlog

Do not start Phase 5 until every task in Phase 0 through Phase 4 is merged and green.

### Task 5.1: Azure OpenAI Resource provider and local HTTP Data plane

**Prerequisites.** Phase 0 through Phase 4 complete.

**References.** [ADR-0007](adr/0007-clean-slate-cutover-and-module-kinds.md), [ADR-0008](adr/0008-entra-scope-chain-and-default-enforcement.md).

**Scope.** Implement `Microsoft.CognitiveServices/accounts` and `deployments` plus `listKeys` and `regenerateKey` on `internal/arm`, paired with an Azure OpenAI HTTP Data plane serving `/openai/deployments/{deployment}/chat/completions`, `/openai/deployments/{deployment}/embeddings`, and `/openai/v1/responses` with Entra `Cognitive Services OpenAI User` RBAC, `disableLocalAuth` enforcement, deterministic offline fixture responses by default, and optional `MINIBLUE_OPENAI_UPSTREAM_URL` forwarding to a local OpenAI-compatible runtime such as Ollama, vLLM, or Foundry Local.

**Completion criteria.** `armtest.Coverage` passes, Azure OpenAI SDK smoke tests pass for chat completions, streaming SSE, and embeddings in deterministic mode, and Entra `dataActions` plus `disableLocalAuth` tests pass.

### Task 5.2: Tier 2 leaf Resource providers on demand

**Prerequisites.** Phase 0 through Phase 4 complete.

**References.** Matching specification pages in [docs/specs/index.md](specs/index.md).

**Scope.** Implement additional control-plane Resource providers cleanly on `internal/arm` one pull request per product as user workloads require them: `apim`, `eventhub`, `servicebus`, `cosmosdb`, `redis`, `dns`, `loadbalancer`, `appgw`, `aci`, `apps`, `sites`, and `aks` control-plane CRUD without custom wire protocols or host container execution.

**Completion criteria.** Each pull request registers its types on `internal/arm`, passes `armtest.Coverage`, implements all `T1` and `T2` scenarios from its `docs/specs/*.md` page, and passes `golangci-lint run ./...`.
