# hsctl Extension Resource Commands Specification

**Related:** [`data-model.spec.md`](data-model.spec.md) (the Extension API kinds and the `hsctl` CLI reference), [`hsctl-terminal-ui.spec.md`](hsctl-terminal-ui.spec.md) (the generated `hsctl tui`, which scopes out the resource commands codified here)

## Purpose

The `hsctl` CLI exposes the HyperShell API as scripting commands: `get`, `list`,
`create`, `update`, `delete`, and `apply`. The core `/api/hypershell/v1` kinds get
these commands from the rh-trex-ai CLI generator. The Extension API kinds
(`AgentRuntime`, `SandboxTemplate`, `ProviderSpec`, `ProviderBinding`,
`InferenceRoute`, `SecretSource`, `Repository`), served under
`/api/hypershell/ext/`, do not come from that generator: the generator targets a
single API prefix and emits only the `v1` kinds, so the extension resource
commands are hand-maintained. This specification defines which extension commands
exist, how they are registered, and how the command set is kept free of drift
against the API and the generated terminal UI descriptor.

## Scope Boundary

In scope: the `hsctl get`, `hsctl list`, `hsctl create`, `hsctl update`, and
`hsctl delete` commands for the Extension API kinds, how they are registered, the
extension URL paths they call, the read-only fields a `get` renders, the source lines
that `hsctl get` writes for an imported resource of every importable Kind, including
the core kinds `Gateway` and `PlatformServiceAccount` (CLI-EXT-07), and the
`SecretSource` material-upload verb (`hsctl secret-source upload`), a hand-maintained
extension command that drives the write-only material-upload operation.

Not in scope: the behavior and generation of `hsctl tui` (see
[`hsctl-terminal-ui.spec.md`](hsctl-terminal-ui.spec.md)), the semantics of the
Extension API endpoints themselves (see [`data-model.spec.md`](data-model.spec.md)),
and the `hsctl apply` reconcile loop, which already handles every Extension kind
including `Repository`. The `Repository` registration guidance that `hsctl get
repository` and `hsctl apply` write, the `hsctl register repository` and `hsctl verify
repository` commands, the
`CITrust` refusal for an unregistered repository, and the default columns of `hsctl
list repositories` are in
[`hsctl-repository-verification.spec.md`](hsctl-repository-verification.spec.md)
(CLI-RVER).

## Requirements

### Requirement: CLI-EXT-01 -- Generator Boundary and Registration

The rh-trex-ai CLI generator SHALL generate resource commands only for the
`/api/hypershell/v1` kinds, because it handles a single API prefix. The Extension
API kinds, served under `/api/hypershell/ext/`, SHALL have hand-written per-kind
command packages registered on the generated `get`, `list`, `create`, and
`delete` parent commands through the shared extension registrar (package
`extgroup`), which places them in the parent command's extension help section.
Their endpoint paths SHALL be hand-maintained alongside the generated core paths.

The extension resource commands SHALL NOT be hard-coded into the generated parent
command files; the generated files SHALL remain editable only by regeneration.

#### Scenario: CLI-EXT-01.01 -- A new extension kind gains resource commands

- GIVEN a new Extension API kind served under `/api/hypershell/ext/`
- WHEN its `get` and `list` command packages are added and registered through the extension registrar
- THEN `hsctl get <kind>` and `hsctl list <kinds>` SHALL appear in the extension help section of their parent commands
- AND no generated parent command file SHALL be hand-edited to make them appear

### Requirement: CLI-EXT-02 -- Read-Back for Every Listable Extension Kind

Every Extension API kind the API server serves with both a list endpoint
(`GET /api/hypershell/ext/<kinds>`) and a get-by-id endpoint
(`GET /api/hypershell/ext/<kinds>/{id}`) SHALL have a corresponding
`hsctl list <kinds>` command and a `hsctl get <kind> <id>` command, consistent
with the other Extension kinds (`AgentRuntime`, `SandboxTemplate`, `ProviderSpec`,
`ProviderBinding`, `InferenceRoute`, `SecretSource`). This SHALL include
`Repository`: `hsctl list repositories` SHALL list the registered Repositories that the
API server returns for the user, which are only the registrations visible to the user
(`data-model.spec.md`, PLAT-DATA-41), and `hsctl get repository <id>` SHALL fetch one
Repository by id.

`hsctl list <kinds>` SHALL accept the standard list flags (search, order-by,
column, output-format) and SHALL page through the full result set the same way the
other Extension list commands do. Looking up a Repository by a human-readable
value SHALL be served through `hsctl list repositories --search`, consistent with
every other Extension list command; `hsctl get` resolves by id.

#### Scenario: CLI-EXT-02.01 -- List registered Repositories

- GIVEN one or more Repositories are registered
- WHEN the user runs `hsctl list repositories`
- THEN the command SHALL call `GET /api/hypershell/ext/repositories` and print the Repositories that the response contains

#### Scenario: CLI-EXT-02.02 -- Read back an applied Repository

- GIVEN a Repository was registered with `hsctl apply`
- WHEN the user runs `hsctl get repository <id>` with that Repository's id
- THEN the command SHALL call `GET /api/hypershell/ext/repositories/{id}` and print that Repository

#### Scenario: CLI-EXT-02.03 -- Apply then verify loop closes

- GIVEN a Repository registered through `hsctl apply`
- WHEN the user lists repositories and then gets the repository by id
- THEN both commands SHALL succeed, so the apply-then-verify loop is complete from `hsctl` alone

### Requirement: CLI-EXT-03 -- get Renders Read-Only Status

`hsctl get repository <id>` SHALL render the full Repository object returned by
the API, including the read-only `status` field (registration and import health).
No extension `get` command SHALL omit a read-only field the API returns.

#### Scenario: CLI-EXT-03.01 -- Inspect import health

- GIVEN a registered Repository whose API representation carries a `status` value
- WHEN the user runs `hsctl get repository <id>`
- THEN the printed object SHALL include the `status` field so the user can follow the Repository's registration and import health

### Requirement: CLI-EXT-04 -- No CLI or TUI Drift

The committed CLI command set and the generated terminal UI descriptor SHALL stay
consistent with the API. When an Extension kind is added to the API, its generated
terminal UI descriptor entry SHALL be regenerated through `make generate-tui`, and
`make check` SHALL fail when the committed descriptor differs from a fresh
generation (see [`hsctl-terminal-ui.spec.md`](hsctl-terminal-ui.spec.md), CLI-TUI-02).
The hand-written extension resource commands SHALL be registered consistently
across `get`, `list`, `create`, and `delete` so that the Extension kinds a user
can create are also the Extension kinds a user can read back.

#### Scenario: CLI-EXT-04.01 -- Descriptor regenerated for a new kind

- GIVEN `Repository` is served by the Extension API
- WHEN a developer runs `make generate-tui` and commits the result
- THEN `make check` SHALL pass and `hsctl tui` SHALL list Repositories without any other source change

#### Scenario: CLI-EXT-04.02 -- Stale terminal UI descriptor

- GIVEN the OpenAPI description changed and the descriptor was not regenerated
- WHEN `make check` runs
- THEN it SHALL fail and name `make generate-tui`

### Requirement: CLI-EXT-05 -- SecretSource Material Upload Command

`hsctl` SHALL provide a `SecretSource` material-upload command,
`hsctl secret-source upload <name> [--agent-runtime <id>] (--value-file <path> | --value-stdin)`,
that uploads the durable material for an already-created, reference-only `SecretSource`
through the api-server write-only material-upload operation
([`data-model.spec.md`](data-model.spec.md), PLAT-DATA-27, and
[`agent-secret-late-binding.spec.md`](agent-secret-late-binding.spec.md), AGT-SEC-14).
The command SHALL resolve the `SecretSource` named by `<name>` - disambiguated by
`--agent-runtime <id>` when a name is owned by more than one `AgentRuntime` - to its id
and SHALL `POST` the material to that `SecretSource`'s material sub-resource.

The material SHALL be read ONLY from a file (`--value-file <path>`) or from standard
input (`--value-stdin`), NEVER from an argv flag, so the secret never appears in shell
history or the process table. The command SHALL require exactly one of `--value-file`
or `--value-stdin` and SHALL reject an invocation that supplies neither or both. The
command SHALL NOT print the uploaded material.

The command SHALL be idempotent: re-running it overwrites the same material at the
server-derived convention path. After a successful upload the user can watch the
owning `AgentRuntime`'s `SecretPending` condition clear through the existing read
commands (AGT-SEC-06, AGT-SEC-07). The command SHALL be a hand-maintained extension
command registered through the shared extension registrar, consistent with CLI-EXT-01;
no generated parent command file SHALL be hand-edited to add it.

#### Scenario: CLI-EXT-05.01 -- Upload material from a file

- GIVEN a reference-only `SecretSource` named `my-secret` on a reachable api-server
- WHEN the user runs `hsctl secret-source upload my-secret --value-file ./key.pem`
- THEN the command SHALL read the material from the file, resolve the `SecretSource` to its id, and `POST` the material to that `SecretSource`'s material sub-resource
- AND it SHALL NOT print the material

#### Scenario: CLI-EXT-05.02 -- Upload material from stdin

- GIVEN a reference-only `SecretSource` named `my-secret`
- WHEN the user pipes material into `hsctl secret-source upload my-secret --value-stdin`
- THEN the command SHALL read the material from standard input and `POST` it to the `SecretSource`'s material sub-resource

#### Scenario: CLI-EXT-05.03 -- Material never comes from an argv flag

- GIVEN a `hsctl secret-source upload` invocation that supplies neither `--value-file` nor `--value-stdin`, or supplies both
- WHEN the command parses its flags
- THEN it SHALL reject the invocation with an error
- AND the command SHALL expose no flag that accepts the material value directly on the command line

#### Scenario: CLI-EXT-05.04 -- Re-upload is idempotent

- GIVEN a `SecretSource` whose material was already uploaded through the command
- WHEN the user runs `hsctl secret-source upload` again for the same `SecretSource` with new material
- THEN the command SHALL overwrite the material at the same convention path through a single material-upload request

---

### Requirement: CLI-EXT-06 -- PlatformGatewayPolicy Commands and Effective-Policies Read-Back

`platform_gateway_policies` is a listable extension kind served under
`/api/hypershell/ext/` (PLAT-DATA-28), so it SHALL get `hsctl list
platform-gateway-policies` and `hsctl get platform-gateway-policy <id>` through the
shared extension registrar (`extgroup`), following the generic read-back pattern
(CLI-EXT-02), and SHALL get `create`, `update`, and `delete` verbs on the same parent
commands. `get` SHALL render the policy's read-only `status`, including the rollout
counts (`status.rollout`) and 24-hour finding counts (CLI-EXT-03). The CLI SHALL
expose the policy's gateways sub-collection (`GET
/platform_gateway_policies/{id}/gateways`, PLAT-PGP-23) as `hsctl list
platformGatewayPolicyGateways POLICY_ID` (alias `platform-gateway-policy-gateways`)
with `--page`, `--size`, `--search`, and `--order-by` flags that pass through to the
API, so a user reads per-gateway rollout one page at a time. The CLI SHALL also
expose reads of the global enforcement toggle (`platform_policy_settings`,
PLAT-DATA-29) and a gateway's effective policies (`GET
/gateways/{id}/effective_policies`, PLAT-PGP-19), following the same registrar
pattern. Policy writes and toggle changes are authorized
by `platform-policy:admin` (SEC-RBAC-30): a CLI write by an unauthorized caller SHALL
surface the API `403` as a denied operation. Generated parent command files SHALL NOT
be hand-edited, and a new kind SHALL be reflected in the TUI through `make
generate-tui`, enforced by `make check` (CLI-EXT-01, CLI-EXT-04).

#### Scenario: CLI-EXT-06.01 -- List, Get, and Status Render Through the Registrar

- GIVEN `platform_gateway_policies` served with list and get-by-id endpoints
- WHEN a user runs `hsctl list platform-gateway-policies` and `hsctl get platform-gateway-policy <id>`
- THEN both commands SHALL be registered through the extension registrar and appear in the parent command's extension help section
- AND `get` SHALL render the policy's read-only status including rollout counts and finding counts

#### Scenario: CLI-EXT-06.02 -- Unauthorized Write Surfaces as Denied

- GIVEN a caller without `platform-policy:admin` or `platform:admin`
- WHEN the caller runs a policy `create`, `update`, `delete`, or a toggle change
- THEN the command SHALL surface the API `403` as a denied operation, not a retryable error

#### Scenario: CLI-EXT-06.03 -- Per-Gateway Rollout Is Listed One Page at a Time

- GIVEN a policy with rollout entries for 500 gateways
- WHEN a user runs `hsctl list platformGatewayPolicyGateways <id> --size 50 --page 2`
- THEN the command SHALL request page 2 of `.../platform_gateway_policies/<id>/gateways` with `size=50` and print its 50 rows
- AND `--size 101` SHALL surface the API `400` naming the `size` parameter

### Requirement: CLI-EXT-07 -- Source File of an Imported Resource

`hsctl get` for each importable Kind (`agentRuntime`, `sandboxTemplate`,
`providerSpec`, `providerBinding`, `inferenceRoute`, `secretSource`, `gateway`,
`ciTrust`, and `platformServiceAccount`; [`data-model.spec.md`](data-model.spec.md),
PLAT-DATA-11) SHALL keep writing the full JSON object of the resource to standard
output, including `repository_id`, `source_commit_sha`, and `source_path`
(CLI-EXT-03), so that standard output stays one JSON document that a script can read.

When `repository_id` is not empty, the command SHALL then read that `Repository` by its
ID and write these lines to standard error:

1. `Source: <repo>/<path> @ <ref>`, where `<repo>` is the repository of PLAT-DATA-11
   ("Source links", "Repository base"), `<path>` is `source_path`, or the import root
   followed by `/` when `source_path` is empty, and `<ref>` is the first 7 characters
   of `source_commit_sha`, or `forge_default_branch` when `source_commit_sha` is empty.
   When `source_path` is empty, the line SHALL end with the text that no file of the
   repository declares the resource, for example a remote base or a generator.
2. `View: <link>`, with the view link of the file, or the link to the import root when
   `source_path` is empty (PLAT-DATA-11, "Source links").
3. `Edit: <link>`, with the edit link of the file, when PLAT-DATA-11 gives one.

The command SHALL build the links only with the rule of PLAT-DATA-11, "Source links".
It SHALL write each character of `<path>` that is a Unicode control character (general
category `Cc`) or a bidirectional formatting character (U+061C, U+200E, U+200F, U+202A
to U+202E, U+2066 to U+2069) as U+FFFD, as for the pull request title of PLAT-DATA-45.
When the rule gives no link, the command SHALL write only the `Source:` line, or no line
when it cannot name the repository.

When the read of the `Repository` returns `403` or `404`, the command SHALL write no
source line and no field of the `Repository`, because the caller cannot read the
registration (PLAT-DATA-41). When the read fails for another reason, the command SHALL
write one line to standard error that says the source of the resource could not be
read, with the error. In both cases standard output and the exit status SHALL be those
of the get. For a resource whose `repository_id` is empty, the command SHALL send no
`Repository` request and write no source line.

A `get` command that the CLI generator writes (for the core kinds, `gateway`) SHALL
become hand-maintained to write these lines: its `cmd.go` SHALL be listed in
`HAND_MAINTAINED` in `scripts/generate-cli.sh`, and its standard output SHALL stay the
same as the generated command's output, as for `hsctl get platformServiceAccount`
(`platform-service-accounts.spec.md`, PLAT-PSA-15, "Imported accounts").

#### Scenario: CLI-EXT-07.01 -- Get names the source file of an imported account

- GIVEN the `Repository` R1 with `provider` `github`, `forge_full_name` `openshift-online/hypershell`, and `forge_default_branch` `main`
- AND the imported `PlatformServiceAccount` `fullsend-hosted` of R1 with `source_path` `.hypershell/base/platform/fullsend-hosted-psa.yaml` and `source_commit_sha` `0123456789abcdef0123456789abcdef01234567`
- WHEN an owner of R1 runs `hsctl get platformServiceAccount <fullsend-hosted id>`
- THEN standard output SHALL be the JSON object of the account, with that `source_path` and `source_commit_sha`
- AND standard error SHALL contain `Source: openshift-online/hypershell/.hypershell/base/platform/fullsend-hosted-psa.yaml @ 0123456`
- AND standard error SHALL contain `View: https://github.com/openshift-online/hypershell/blob/0123456789abcdef0123456789abcdef01234567/.hypershell/base/platform/fullsend-hosted-psa.yaml`
- AND standard error SHALL contain `Edit: https://github.com/openshift-online/hypershell/edit/main/.hypershell/base/platform/fullsend-hosted-psa.yaml`

#### Scenario: CLI-EXT-07.02 -- A caller who cannot read the Repository gets no source

- GIVEN the imported account `fullsend-hosted` of CLI-EXT-07.01
- WHEN an owner of the account who is not an owner or the registrant of R1, and not a `platform:admin`, runs `hsctl get platformServiceAccount <fullsend-hosted id>`, and the read of R1 returns `404`
- THEN standard output SHALL be the JSON object of the account
- AND standard error SHALL contain no `Source:`, `View:`, or `Edit:` line and no field of R1
- AND the command SHALL exit with status 0

#### Scenario: CLI-EXT-07.03 -- A resource without a file and a REST-created resource

- GIVEN the imported `SandboxTemplate` `st-remote` of R1 with an empty `source_path` and `source_commit_sha` C1, and the REST-created `SandboxTemplate` `st-local`
- WHEN an owner of R1 runs `hsctl get sandboxTemplate` for each of them
- THEN for `st-remote`, standard error SHALL contain a `Source:` line that names `openshift-online/hypershell/.hypershell/` and says that no file of the repository declares the resource, and a `View:` line with `https://github.com/openshift-online/hypershell/tree/<C1>/.hypershell`, and no `Edit:` line
- AND for `st-local`, the command SHALL send no `Repository` request and SHALL write no source line
