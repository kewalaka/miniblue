# Hand-written type registrations and mandatory conformance suite

Each Resource provider registers hand-written `arm.Type` declarations, accepts any `YYYY-MM-DD` `api-version` value with an optional preview suffix, and pairs every registered type and child type with an `armtest.Sample`. Continuous Integration runs `armtest.Coverage` and `armtest.Run` against the full server handler to verify case-preserving identifiers, `PUT` replacement rules, `PATCH` modes, missing-parent `404` responses, child and scope cascade deletion, idempotent defaults, and Azure error envelopes across 100 percent of registered types.

## Considered options

- **Allow-list gating on `APIVersions`.** Rejected because allow-lists break whenever Terraform providers or Azure SDKs bump their pinned versions even when the resource payload shape has not changed.
- **Code generation from Azure REST specifications.** Rejected because hand-written `arm.Type` definitions average 30 lines and express behavioral hooks that static schemas omit.
