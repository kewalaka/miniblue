# Architecture

## Request flow

```
Client: Terraform, Azure CLI, or Azure SDK
    |
    v
HTTP :4566  or  HTTPS :4567
    |
    v
HTTP Router and Middleware
    |
    +-- StructuredLogger
    +-- PanicRecovery
    +-- RequestID and AzureHeaders
    |
    v
Route Dispatch
    |
    +-- /health, /metrics, /_miniblue/cloud.json  -->  Server endpoints
    +-- /metadata/*                               -->  Cloud metadata and IMDS tokens
    +-- /{tenant}/oauth2/*, /{tenant}/discovery/* -->  OIDC token and JWKS endpoints
    +-- /v1.0/*                                   -->  Microsoft Graph Directory
    +-- /subscriptions/*, /providers/*            -->  ARM Engine
    +-- Host and path Data planes                 -->  Storage, Key Vault, App Configuration, ACR, Event Grid
    |
    v
Emulator State and Sidecar Provisioners
    |
    +-- File-backed Store with atomic write-through
    +-- Optional external SQL and PostgreSQL sidecar containers
```

## Module structure

miniblue organizes product support into three module kinds:

- **Resource provider.** Declares an `arm.Type` registration and optional `arm.Hooks` on `internal/arm.Engine`. The engine handles ID parsing, canonicalization, `api-version` checks, scope and parent existence, Entra role-based access control, Azure Policy evaluation, resource locks, patch semantics, synchronous completion headers, and cascade deletes.
- **Data plane.** Serves product-specific HTTP protocols for Blob, Queue, and Table Storage, Key Vault secrets, keys, and certificates, App Configuration key-values, Container Registry v2 manifests and blobs, and Event Grid webhook delivery. Each Data plane lives beside its Resource provider under `internal/providers/<product>/` and checks control-plane auth flags and Entra `dataActions` through a shared authorization module.
- **Sidecar provisioner.** Connects from Resource provider `After` hooks to a user-supplied external database container such as `mcr.microsoft.com/mssql/azure-sql-db-server` or `postgres` to create and drop catalogs when configured.

## Emulator state

All control-plane resources, Directory objects, and in-process Data plane records persist in one concrete file-backed `store.Store`. Every write serializes to a sibling `.tmp` file and renames atomically into place, so restarting miniblue preserves local state without an external backing database.

## Identity and governance

miniblue embeds an Entra ID Directory with users, groups, applications, and service principals, exposed over Microsoft Graph `/v1.0`, OIDC/JWKS endpoints, and Managed Identity IMDS token endpoints. Every startup seeds a bootstrap tenant, `Tenant Root Group`, default subscription, and bootstrap administrator application so native `az`, Terraform, and `DefaultAzureCredential` work out of the box while role assignments, Policy initiatives, Policy exemptions, and Resource locks are enforced along the full Scope chain. Set `MINIBLUE_AUTH_MODE=permissive` to bypass token, role, and policy checks in unit tests that exercise resource shapes in isolation.
