# Coding Standards

Read before writing code and again at review. Challenge any review that contradicts this guidance.

## "The best part is no part"

- Push back on requirements that do not earn their complexity.
- Before you build, can you subtract?  Delete speculative and unused code pathways.
- Re-use existing codebase primitives.
- Make the smallest change that solves the problem.

## Strategic Coding & Hygiene

- Prioritise the long-term health of the system.  Fix workarounds, do not build on them.
- No backward compatibility by default (e.g. legacy shims or dual-path code), unless *explicitly* requested by a human.
- Any content for humans (docs, UI) must be free of AI filler (use the `/unslop` skill).

## Architecture

- Design deep modules that hide substantial complexity behind a small interface, placed at a clean, natural seam.
- Core domain logic must not depend on outward details (e.g. frameworks or I/O), push these side effects to the edge.
- Document the data shape and invariants with the human before writing logic.

## Idempotency & State

- Derive every step from current state not from assumptions about a prior run.
- Any artifact left behind (e.g. locks, partial writes) must be detectable as stale by the next run, regardless of where a crash occurred.

## Verification

- Reproduce bugs with a failing test before fixing them.
- Prove it works by inspecting real outputs. Distrust self-reports.
- When a bug or bad pattern slips through, make a test or lint rule so it cannot recur.
- Do not suppress errors, and ensure error messages describe the failure state rather than the expectation.

## CI & Pull requests

- Mechanical rules should be enforced by CI.
- Use brief Conventional Commits & PR titles (e.g. `feat:`, `feat!:`, `fix:`, `docs:`, `test:`, `chore:`, etc.).
