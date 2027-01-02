# Entra directory, scope chain hierarchy, and default governance enforcement

Miniblue models an explicit Entra Directory in `internal/entra` that separates Application client registrations from Service principal enterprise identities, exposes Microsoft Graph `/v1.0` and Instance Metadata token endpoints, and resolves every control-plane and data-plane check through a dynamic Scope chain from resource to resource group, subscription, management group lineage, and tenant root. Role-based access control, data-plane `dataActions` with `disableLocalAuth` and `allowSharedKeyAccess`, policy assignments, policy initiatives, policy exemptions, and resource locks are enforced by default rather than gated behind opt-in flags. Empty Emulator state seeds a bootstrap tenant, `Tenant Root Group`, default subscription, and a bootstrap `miniblue` Application whose Service principal holds control-plane and data-plane Owner at `/`, with `MINIBLUE_AUTH_MODE=permissive` available as an explicit bypass.

## Considered options

- **Syntactic URL parent walking for inheritance.** Rejected because `/subscriptions/{id}` URLs do not contain management group parents, and subscriptions move between management groups at runtime in Landing Zone deployments.
- **Collapsing `clientId` and `principalId` into one identifier.** Rejected because Terraform `azuread`, managed identities, and role assignments require distinct Application `appId` and Service principal `id` values.
- **Opt-in `MINIBLUE_RBAC=enforce` and `MINIBLUE_POLICY=enforce` flags.** Rejected because forgotten environment variables produce silent false passes during Landing Zone governance and `DefaultAzureCredential` least-privilege tests.
