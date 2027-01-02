# Resource provider specifications

These specification pages map Azure Resource Manager contracts, client quirks, and verification scenarios to `internal/arm`. Each page lists a product's resource types, client expectations, and scenarios to implement alongside `armtest` samples.

## How to use these pages

When implementing or extending a Resource provider, follow four steps:

1. Open the product's specification page below and read its `Types`, `Hooks`, and `Pitfalls` sections.
2. Encode `T1` rows as the `armtest.Sample` for each registered `arm.Type` and `T2` rows as table-driven tests in `internal/providers/<product>/*_test.go` or `tests/arm_<product>_test.go`.
3. Add `T3` Terraform acceptance fixtures only where `docs/PLAN.md` specifies them.
4. Skip rows marked `Dropped` or out-of-scope data planes.

Scenario tiers are `T1` generic engine conformance via `armtest`, `T2` in-process HTTP scenarios, `T3` Terraform acceptance fixtures, `T4` SDK or `az` client smoke tests, and `T5` ARM template deployments.

## Specifications

| Page | Area | Plan phase in [PLAN](../PLAN.md) | Scenarios |
|---|---|---|---|
| [Resource groups](resource-groups.md) | resourceGroups | Phase 1.4 | 8 / 0 |
| [Subscriptions and providers](subscriptions-providers.md) | subscriptions, locations, providers | Phase 1.4, Phase 2.1 | 9 / 5 |
| [Deployments](deployments.md) | deployments, exportTemplate | Phase 1.2 | 18 / 3 |
| [Storage](storage.md) | accounts, PATCH, actions, containers, queues, tables | Phase 1.4 | 16 / 1 |
| [Key Vault](key-vault.md) | vaults, secrets, keys, certificates | Phase 1.4 | 20 / 2 |
| [Virtual Network](virtual-network.md) | vnets, subnets, peerings, NSGs | Phase 1.4, Phase 3.2 | 12 / 0 |
| [Managed Identity](managed-identity.md) | userAssignedIdentities, federatedIdentityCredentials | Phase 1.4 | 13 / 1 |
| [Compute](compute.md) | availabilitySets, virtualMachines | Phase 1.4 | 8 / 1 |
| [Disk](disk.md) | disks, diskOperations | Phase 1.4 | 10 / 0 |
| [App Configuration](app-configuration.md) | configurationStores, soft-delete, data plane | Phase 1.4 | 35 / 2 |
| [Container Registry](container-registry.md) | registries, credentials, replications | Phase 1.4 | 17 / 2 |
| [Event Grid](event-grid.md) | topics, systemTopics, eventSubscriptions | Phase 1.4 | 19 / 1 |
| [Management groups](management-groups.md) | managementGroups, hierarchy, MG-scope policy | Phase 2.1 | 32 / 1 |
| [Authorization](authorization.md) | roleAssignments, roleDefinitions, RBAC enforcement | Phase 2.3 | 11 / 0 |
| [Log Analytics](log-analytics.md) | workspaces | Phase 3.1 | 9 / 0 |
| [Insights](insights.md) | components, diagnosticSettings, actionGroups | Phase 3.1 | 13 / 1 |
| [SQL](sql.md) | servers, databases, firewallRules | Phase 4.2 | 20 / 2 |
| [API Management](api-management.md), [provider notes](api-management-provider-notes.md) | service, apis, operations, products, namedValues, backends | Phase 5.2 | 51 / 1 |
| [Event Hubs](event-hubs.md) | namespaces, eventhubs, authorizationRules | Phase 5.2 | 8 / 1 |
| [Service Bus](service-bus.md) | namespaces, queues, topics, subscriptions, rules | Phase 5.2 | 21 / 1 |
| [Redis](redis.md) | redis, firewallRules | Phase 5.2 | 9 / 1 |
| [Cosmos DB](cosmos-db.md) | databaseAccounts, throughput, SQL children | Phase 5.2 | 23 / 2 |
| [Container Instances](container-instances.md) | containerGroups, actions | Phase 5.2 | 10 / 0 |
| [App Service](app-service.md) | serverfarms, sites | Phase 5.2 | 15 / 0 |
| [Load Balancer](load-balancer.md) | loadBalancers | Phase 5.2 | 3 / 0 |

## Cross-cutting references

| Page | Content |
|---|---|
| [Cross-cutting](cross-cutting.md) | Generic engine contract `X1` through `X27`, resource groups, providers, deployments, hierarchy, and client smoke scenarios. |
| [Client suites](client-suites.md) | Multi-client smoke testing patterns across Azure SDK for Go, Python SDK, `az`, and Terraform, plus TLS trust wiring. |
| [Engine lessons](engine-lessons.md) | Shared `internal/arm` helper rules for name validation, ID parsing, error codes, paging, secrets, soft-delete, and `POST` actions. |
