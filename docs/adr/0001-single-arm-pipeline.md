# Single Azure Resource Manager engine for all control-plane resources

`internal/arm.Engine` owns routing, request validation, patch merging, authorization, policy admission, resource locks, defaults, and persistence for every Resource provider instance, collection, and instance action across all management scopes. Template deployments in `Microsoft.Resources/deployments` call `Engine.Resolve` and `Engine.Do` directly in-process so caller principals, role checks, policy admission, and resource locks apply identically to direct HTTP writes and template resources. Only Data plane protocols, Entra Graph and OAuth2 endpoints, cloud metadata endpoints, and provider-level non-resource operations such as `checkNameAvailability` mount directly on the HTTP router.

## Considered options

- **Per-provider chi route handlers.** Rejected because each handler re-implements URL casing, patch merging, error envelopes, cascade deletion, access control, and policy evaluation inconsistently.
- **Re-entering the HTTP router via `httptest` during template deployments.** Rejected because re-parsing HTTP requests drops typed request context and couples template orchestration to transport middleware.
