# Single file-backed store for emulator state

`internal/store.Store` is a single concrete implementation with no `Backend` interface, no `PostgresBackend`, and no separate memory-only mode. `store.Open` requires a file path, loads the JSON snapshot into an in-memory `map[string][]byte` guarded by `sync.RWMutex`, verifies a `SchemaVersion` stamp before binding network ports, and persists every mutation atomically via a temporary file and `os.Rename`. Bare runs default `MINIBLUE_STATE_FILE` to `~/.miniblue/state.json`, container runs default to `/data/state.json`, and Go tests pass a `t.TempDir` path so every test exercises the real snapshot load and atomic write-through path.

## Considered options

- **`PostgresBackend` via `DATABASE_URL`.** Rejected because `internal/arm` serializes writes under an in-process Go mutex, so multi-process sharing is unsupported, while `JSONB` alters 64-bit integer precision, pulls a SQL driver into `internal/store`, and collides with the PostgreSQL Sidecar provisioner.
- **Separate `MemoryBackend` and `PERSISTENCE=1` background ticker.** Rejected because `FileBackend` already wraps an in-memory byte map, a 30-second ticker loses writes on crash, and running unit tests on a memory-only type hides serialization bugs until restart.
