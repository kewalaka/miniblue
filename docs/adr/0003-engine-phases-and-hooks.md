# Transport-independent engine phases and locked hooks

`internal/arm.Engine` separates `Resolve` from `Do` and executes writes through a fixed sequence of phases. `Resolve` checks routing and `api-version` format, the HTTP adapter decodes JSON with `json.Number`, `Do` checks the control-plane `Authorizer` and active resource locks, acquires the store write lock to verify `ScopeExists` and load `Current`, shapes the envelope and applies RFC 7386 or tags-only patch rules, runs the policy `Admitter` against the proposed document, runs `Hooks.Validate` and idempotent `Hooks.Defaults`, persists atomically, and runs `Hooks.After` outside the lock. Any store or resolver error in any phase fails closed with `500 InternalServerError`.

## Considered options

- **Running hooks outside the write lock.** Rejected because `Validate` and `Defaults` need race-free access to `Current` to enforce immutable properties and preserve generated identifiers, keys, and timestamps across repeated `PUT` calls.
- **Declarative validation fields on `arm.Type`.** Rejected because regular-expression, immutability, and uniqueness checks are shorter and clearer as plain Go functions in `Hooks`.
