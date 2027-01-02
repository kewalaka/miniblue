# Authorization

> Engine fit: hooks for `roleAssignments` and `roleDefinitions`; `arm.Authorizer` seam for RBAC enforcement ([ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md), [PLAN](../PLAN.md) Phase 2.3).

Real latest stable api-version is 2022-04-01 for both types.

## Types

| Resource type | api-versions seen (real latest `(verify)`) | Scopes | Children | Non-CRUD ops | Engine fit | Needs (ADR seams) | Value | Effort |
|---|---|---|---|---|---|---|---|---|
| `Microsoft.Authorization/roleAssignments` | 2022-04-01 | tenant, management group, subscription, RG, resource, nested resource (extension resource at every scope) | none | list at scope with `$filter` (`atScope()`, `principalId eq`); `GET` and `DELETE` by full id | hooks (+ duplicate detection in `Validate`) | `Request.Current`, `Hooks{Validate, Defaults}`, `PatchMode` `PatchNone`, list override, `Reader` cross-lookups | H | S |
| `Microsoft.Authorization/roleDefinitions` | 2022-04-01 | management group, subscription, RG, resource; tenant for `GET` by id | none | `$filter`; paged list | hooks + built-in seed | list override and paging, built-in seed data ([ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md)) | H | S |
| RBAC enforcement on ARM calls | n/a | all | none | none | `Authorizer` seam | `arm.Authorizer`, enforced by default with `MINIBLUE_AUTH_MODE=permissive` escape hatch ([ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md)) | H | M |

Spec also lists `permissions`, deny assignments and `providerOperations`. Deny assignments and ABAC conditions are out of scope ([ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md)).

## roleAssignments hooks and filter rules

| Rule | Error or behaviour |
|---|---|
| Name must be a GUID | 400 `InvalidRoleAssignmentId` |
| `properties.roleDefinitionId` must resolve to a built-in GUID or a custom definition along the `ScopeChain` | 400 `RoleDefinitionDoesNotExist` |
| `properties.principalId` must be a GUID and exist in `internal/entra` (unless `principalType` or permissive mode skips directory existence) | 400 `InvalidPrincipalId` or `PrincipalNotFound` |
| `Current != nil` and immutable fields (`principalId`, `roleDefinitionId`, or `scope`) changed | 400 `RoleAssignmentUpdateNotPermitted` |
| Another assignment at the same scope has the same `principalId` and role GUID under a different name | 409 `RoleAssignmentExists` |
| `Defaults` | Set `properties.scope` to `r.ID.Scope.String()`, preserve `Current.properties.createdOn` on update, update `updatedOn` when properties change, and echo `principalType`, `condition`, `conditionVersion`, `delegatedManagedIdentityResourceId`, and `description` |
| Collection `GET` `$filter` | Empty filter returns assignments at, above (via `ScopeChain`), and below scope; `atScope()` returns at and above; `principalId eq '{id}'` filters by principal; unknown clauses return 400 `UnsupportedQuery` |

## Legacy implementation gaps

Ordered by value. Bugs carry `file:line` in legacy `internal/services/authorization/handler.go`.

- Role assignment PUT regenerates `createdOn` and `updatedOn` on every call (`:206-207`), and there is no validation beyond checking that `properties` is present. GUID name, `principalId`, `roleDefinitionId` resolution, immutable fields, and duplicates are all unchecked.
- There is no duplicate detection; a second assignment for the same principal, role, and scope is accepted.
- The storage key is `authorization:roleAssignment:<scope as sent>:<name>` (`:169`), so it is case-sensitive.
- DELETE of a missing assignment returns 404; real ARM returns 204. DELETE of an existing one returns 200 with the body, which matches the spec (200 or 204).
- Contributor is seeded with `actions ["*"]` and empty `notActions` (`:31`, `:369`), so it equals Owner. [ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md) specifies the required `notActions` and `dataActions` rules.
- Tenant-level `GET /providers/Microsoft.Authorization/roleDefinitions/{id}` is rejected because `parseAuthorizationPath` returns not-ok when the marker is at index 0 (`:102-104`). Only 9 built-ins are seeded (`:29-38`).
- Role definition list handles only `$filter=roleName eq '...'` (`:316-319`); there is no `atScopeAndBelow`, no `type eq` filter, and no paging.
- Role definition PUT on a built-in ID returns 400 and custom DELETE returns 204 or 404 (`:343`). Real DELETE of an existing definition returns 200 with the body (200 or 204 in the spec).
- Management-group and nested-resource scopes are served by the generic path parse in the middleware (`:45-53`), but nothing in the tests exercises them `(verify)`.
- Enforcement design is specified in [ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md).
- Existing tests are `internal/services/authorization/handler_test.go` and `internal/server/authorization_test.go`. For Terraform, `tests/terraform/azurerm/identity-rbac` covers `azurerm_role_assignment`, and there is no `azapi` fixture.

## Scenarios

### roleDefinitions

| ID | Behaviour (real Azure) | Expect | Tier | Notes |
|---|---|---|---|---|
| G1-T48 | Custom role lifecycle at subscription scope | `PUT /subscriptions/{s}/providers/Microsoft.Authorization/roleDefinitions/{guid}` returns 201 (spec lists 201 only); `GET` returns 200; update via `PUT` returns 201 `(verify)`; `DELETE` returns 200; `GET` after returns 404 | T2 | 404 code `(verify)`; `RoleDefinitionNotFound` is not confirmed. Real role names must be unique and the ID must be a GUID `(verify)`. Spec lists 201 for update, so asserting 200 may be wrong. |
| G1-T49 | List at subscription scope includes built-ins | `GET .../roleDefinitions` returns 200; contains Owner, Contributor, and Reader with `properties.type` `BuiltInRole`; a custom role appears with `CustomRole`; each item has `id`, `name`, `roleName`, `permissions`, `assignableScopes` | T1/T2 | The 2022-04-01 property is `type`, not `roleType`. Needs the built-in seed. |
| G1-T50 | Filter and page the list | `GET .../roleDefinitions?$filter=roleName eq '{name}'` returns 200 with only the matching definition; a large result returns `nextLink` | T2 | Needs list override and paging. Real paging is `nextLink`, not a `hasMore` flag. Page size `(verify)`. Spec also defines `atScopeAndBelow`. |
| G1-T51 | Get a built-in by ID at tenant level | `GET /providers/Microsoft.Authorization/roleDefinitions/{guid}` returns 200 with the built-in | T2 | Spec has the by-ID form. Returns 404 today (see gaps). Needs the `Get`-fallback seam if the type moves. |

### roleAssignments

See `roleAssignments hooks and filter rules` above for the hooks that implement these.

| ID | Behaviour (real Azure) | Expect | Tier | Notes |
|---|---|---|---|---|
| G1-T52 | Assignment lifecycle at subscription scope | `PUT .../roleAssignments/{guid}` body `{properties:{roleDefinitionId, principalId, principalType}}` returns 201; `properties.scope` `/subscriptions/{s}`, `principalId`, and `roleDefinitionId` echoed; `createdOn` stable across reads; `GET` returns 200; `DELETE` returns 200; `GET` after returns 404 | T1/T2/T3 | PUT returns 200 or 201 in the spec. 404 code `RoleAssignmentNotFound` `(verify)`. T3 is the existing `azurerm_role_assignment` fixture. |
| G1-T53 | Assignment at other scopes | `PUT` at management group, RG, resource, and nested-resource scope returns 201; `properties.scope` equals the path scope; `id` is `{scope}/providers/Microsoft.Authorization/roleAssignments/{guid}` | T1/T2 | Resource-scope existence follows [ADR-0003](../adr/0003-engine-phases-and-hooks.md). Management-group path shape `(verify)`. |
| G1-T54 | List at scope | `GET {scope}/providers/Microsoft.Authorization/roleAssignments` returns 200 `{value:[...]}` containing the created assignment; `$filter=atScope()` and `principalId eq '{id}'` narrow the result | T2 | Scope chain hierarchy resolved via [ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md). |
| G1-T55 | Non-GUID assignment name | `PUT .../roleAssignments/not-a-guid` returns 400 `InvalidRoleAssignmentId` | T1/T2 | Code `(verify)`. Maps to the `Invalid` armtest case. |
| G1-T56 | Duplicate assignment | A second `PUT` with the same principal, role, and scope under a different name returns 409 `RoleAssignmentExists` | T2 | Assert 409; 400 is wrong. Same name and same content is idempotent (200). |
| G1-T57 | Unknown role definition | `PUT` with a `roleDefinitionId` that resolves to nothing returns 400 `RoleDefinitionDoesNotExist` | T2 | Code and status `(verify)`; 404 `RoleDefinitionNotFound` is not confirmed. Built-in by trailing GUID, or custom at the scope or an ancestor. |

### Enforcement

| ID | Behaviour (real Azure) | Expect | Tier | Notes |
|---|---|---|---|---|
| G1-T58 | RBAC scope inheritance on ARM calls | Reader at subscription lets `GET` of a resource below it return 200 and makes `PUT` return 403 `AuthorizationFailed`; an assignment at RG A grants nothing in sibling RG B (403); an assignment at a parent Management group applies to subscriptions and resource groups below | T2 | Enforced by default ([ADR-0008](../adr/0008-entra-scope-chain-and-default-enforcement.md)), with `MINIBLUE_AUTH_MODE=permissive` as the opt-out escape hatch. |

## Pitfalls

- Real Azure returns 409 `RoleAssignmentExists` on a duplicate; asserting 400 `RoleAssignmentAlreadyExists` would be wrong.
- Assignment names must be GUIDs. Real Azure rejects other names with 400 on the ARM call itself, not only in a client tool.
- The 2022-04-01 role-definition property is `type` (`BuiltInRole` or `CustomRole`); there is no `roleType`.
- The role-definition PUT spec documents 201 only. A strict SDK client can reject a 200 on update.
- Paging uses `nextLink`; do not invent a `hasMore` field.
- A role definition is addressed by its GUID name; `roleName` is a property and is matched by `$filter`, not by the URL.
- DELETE of a missing role assignment is 204, not 404.
- Contributor must not be able to write or delete role assignments (`notActions` includes `Microsoft.Authorization/*/Write` and `*/Delete`); seeding it as `*` hides the difference between Contributor and Owner.
- Role assignments are extension resources, so they can sit under any resource ID and the engine must accept arbitrary parent scopes without an existence check.

## Dropped

| ID | Reason |
|---|---|
| (none) | All source ids G1-T48 to G1-T58 are in the tables above; G1-T58 is a deferred row. |
