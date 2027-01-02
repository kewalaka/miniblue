# Strict rejection of unregistered resource types

Unregistered Azure Resource Manager namespaces and resource types return `404 InvalidResourceType` rather than accepting arbitrary passthrough documents. Every supported type is explicitly registered on `internal/arm.Registry` with a mandatory `armtest` conformance sample.

## Considered options

- **Permissive passthrough by default.** Rejected because typos in SDK or REST calls succeed silently and hide missing emulator coverage.
- **Embedded `bicep-types` runtime validation.** Rejected because bundling tens of megabytes of schema files duplicates validation that `azapi` and Bicep already run on the client.
