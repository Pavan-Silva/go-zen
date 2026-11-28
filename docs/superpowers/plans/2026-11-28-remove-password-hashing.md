# Remove Password Hashing Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove `auth.HashPassword` and `auth.ValidatePassword` from Zen v2, drop bcrypt as a direct root-module dependency, and update all documentation.

**Architecture:** Delete the helper source file and its dedicated tests, tidy both Go modules, then update the changelog and canonical docs. The root `auth` package keeps every provider, including `BasicAuth`, which delegates credential checking to an application-supplied `Validate` function.

**Tech Stack:** Go 1.27.0, `golang.org/x/crypto/bcrypt` removal, VitePress docs, `go mod tidy`, `go test`.

**Spec:** `/private/var/folders/lw/y76g_k6x103_tdr30fvm8djc0000gn/T/opencode/password-removal-design.md`

## Global Constraints

- v2 is unreleased, so breaking changes are allowed and must be recorded in `CHANGELOG.md` under `v2.0.0`.
- Keep `go 1.27.0` and `toolchain go1.27.4` unchanged.
- No replacement helper and no new dependency.
- BasicAuth, JWT, OAuth2, OIDC, sessions, API keys, and RBAC stay unchanged.
- Commit source and docs changes separately.
- Do not push, review, or merge.

## Review Focus

- External callers: removed symbols must no longer resolve; Task 1 verifies `go doc` fails for both names.
- Dependency graph: the root module must not require `golang.org/x/crypto` directly; it may remain indirect through `golang.org/x/crypto/sha3` via `go-playground/validator/v10`. Task 1 checks `go.mod`, `go.sum`, and `go mod why`.
- BasicAuth: removing helpers must not break provider tests; Task 1 runs targeted and full auth tests.
- Bench module: the local `replace` must still build after root dependency removal; Task 1 validates `bench/`.
- Documentation: no stale helper references or broken snippets may remain; Task 2 greps docs and compiles snippets.

---

### Task 1: Remove helper source, tests, and bcrypt dependency

**Files:**
- Delete: `auth/password.go`
- Modify: `auth/auth_test.go:14-50`
- Modify: `auth/jwt.go:1-4`
- Modify: `go.mod`, `go.sum`
- Modify: `bench/go.mod`, `bench/go.sum` if `go mod tidy` changes them

**Interfaces:**
- Consumes: none.
- Produces: `auth` package without `HashPassword` or `ValidatePassword`; root module without a direct `golang.org/x/crypto` requirement.

- [ ] **Step 1: Confirm the API exists before removal**

Run:

```bash
go doc github.com/Pavan-Silva/go-zen/v2/auth.HashPassword
go doc github.com/Pavan-Silva/go-zen/v2/auth.ValidatePassword
```

Expected: both commands print their current signatures.

- [ ] **Step 2: Delete `auth/password.go`**

Remove the file entirely. Do not leave stubs or deprecated aliases.

- [ ] **Step 3: Remove the four helper tests from `auth/auth_test.go`**

Delete these functions exactly:

- `TestValidatePassword_Bcrypt`
- `TestValidatePassword_Empty`
- `TestHashPassword_PanicsOnMultipleCosts`
- `TestValidatePassword_InvalidFormat`

Leave every other test in the file unchanged.

- [ ] **Step 4: Update the `auth` package comment**

In `auth/jwt.go`, change:

```go
// (JWT, OAuth2, OIDC, Basic, API key, session, password). Each provider
```

to:

```go
// (JWT, OAuth2, OIDC, Basic, API key, session). Each provider
```

- [ ] **Step 5: Confirm the API is gone**

Run:

```bash
go doc github.com/Pavan-Silva/go-zen/v2/auth.HashPassword
go doc github.com/Pavan-Silva/go-zen/v2/auth.ValidatePassword
```

Expected: both commands fail with a missing-symbol error.

- [ ] **Step 6: Tidy and inspect the root module**

Run:

```bash
go mod tidy
go mod why -m golang.org/x/crypto
grep -n 'golang.org/x/crypto' go.mod go.sum
```

Expected: `go mod why` reports the indirect validator → `sha3` path; `grep` may show the `// indirect` line only.

- [ ] **Step 7: Validate the root module**

Run:

```bash
gofmt -l .
git diff --check
go build ./...
go vet ./...
go test -count=1 ./...
go test -count=1 ./auth -run 'TestBasicAuth|TestMiddleware'
go test -race -count=1 ./...
go mod verify
```

Expected: every command exits 0; `gofmt -l .` prints nothing.

- [ ] **Step 8: Validate the bench module**

Run:

```bash
cd bench
go mod tidy
go build ./...
go vet ./...
go test -count=1 ./...
```

Expected: every command exits 0. `bench/go.mod` may keep `golang.org/x/crypto` if Gin or Echo still require it.

- [ ] **Step 9: Commit the source change**

Run:

```bash
git add auth/password.go auth/auth_test.go auth/jwt.go go.mod go.sum bench/go.mod bench/go.sum docs/superpowers/plans/2026-11-28-remove-password-hashing.md
git commit -m "refactor(auth): remove password hashing helpers"
```

If `git add` reports a path does not exist, omit that path and continue.

---

### Task 2: Update changelog and canonical docs

**Files:**
- Modify: `CHANGELOG.md:31-46`
- Modify: `/Volumes/Backup/Dev Projects/zen-docs/docs/auth/overview.md:165-184`
- Modify: `/Volumes/Backup/Dev Projects/zen-docs/docs/auth/basic.md:56`

**Interfaces:**
- Consumes: Task 1's removed API.
- Produces: docs with no `HashPassword`, `ValidatePassword`, or bcrypt references.

- [ ] **Step 1: Record the breaking change**

Add this bullet at the end of the `### Removed` list in the `v2.0.0` section of `CHANGELOG.md`:

```markdown
- `auth.HashPassword` and `auth.ValidatePassword`; hash passwords in your application with a library you choose and validate them in your own `BasicAuth.Validate` function
```

- [ ] **Step 2: Remove the password-helper docs section**

Delete the whole `## Password Helpers` section, including its code block and following paragraph, from `docs/auth/overview.md`. Keep `## Providers` immediately after the preceding auth helper notes.

- [ ] **Step 3: Replace the BasicAuth recommendation**

In `docs/auth/basic.md`, replace:

```markdown
- For stored hashes, validate with `auth.ValidatePassword(hash, plain)` inside `Validate`; create hashes with `auth.HashPassword`. See the [auth overview](/auth/overview).
```

with:

```markdown
- Hash and verify passwords inside your own `Validate` function with a library you choose.
```

- [ ] **Step 4: Validate the docs**

Run:

```bash
grep -R -n 'HashPassword\|ValidatePassword\|bcrypt' docs && exit 1 || true
python3 /private/var/folders/lw/y76g_k6x103_tdr30fvm8djc0000gn/T/opencode/validate_docs.py
npm run build
git diff --check
```

Expected: grep prints nothing; validation reports links, JSON, snippets, and `docs validation OK`; build completes; `git diff --check` exits 0.

- [ ] **Step 5: Commit the docs change**

Run:

```bash
git add -A
git commit -m "docs: remove password helper references"
```

Expected: clean working tree in `zen-docs`; nothing pushed.
