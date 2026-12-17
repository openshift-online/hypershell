# hsctl Repository Verification Specification

**ID prefix:** CLI-RVER

**Related:** [`data-model.spec.md`](data-model.spec.md) (PLAT-DATA-10 `Repository`
create, PLAT-DATA-37 create checks, PLAT-DATA-38 verification states, PLAT-DATA-41 access and challenge visibility, PLAT-DATA-42 `CITrust` and the
verified `Repository`, PLAT-DATA-43 verification request, PLAT-DATA-44 verification
mode, PLAT-DATA-45 registration guidance),
[`hsctl-extension-commands.spec.md`](hsctl-extension-commands.spec.md) (the extension
resource commands that this spec extends),
[`hsctl-browser-build.spec.md`](hsctl-browser-build.spec.md) (the browser build of the
same command tree),
[`../web-console/repository-registrations.spec.md`](../web-console/repository-registrations.spec.md)
(the web console surface that shows the same guidance)

## Purpose

A `Repository` registration starts `Pending`. Only the repository itself can verify
it: a maintainer commits `.hypershell/registration.yaml` with this instance, the
recorded repository ID, and the challenge on the forge-reported default branch
(PLAT-DATA-38, PLAT-DATA-39). This spec defines how `hsctl` starts a registration and
guides it to `Verified`: it creates a registration with `hsctl register repository`, it
shows the registration guidance of PLAT-DATA-45 after `hsctl register repository` and
`hsctl apply` and in `hsctl get repository`, it requests a verification with `hsctl
verify repository`, and it explains a `CITrust` refusal for a repository that has no
verified registration. The guidance content, the links, and the choice of guidance are defined
once in PLAT-DATA-45. This spec defines where and how `hsctl` writes them.

## Requirements

### Requirement: CLI-RVER-01 -- Registration Guidance in get and apply

`hsctl get repository <id>` SHALL keep writing the full JSON object of the
`Repository` to standard output (CLI-EXT-03), so that a script can read it. After the
object, it SHALL write the guidance of the `Repository` to standard error, so that
standard output stays one JSON document.

`hsctl apply` SHALL write the guidance of each `Repository` that it creates or
updates, after the result line of that `Repository`. It SHALL write the guidance to
standard output in the text output, and to standard error with `-o json`, so that
standard output stays one JSON document. It SHALL take the `Repository` from the
response of its write, and SHALL write no guidance with `--dry-run` or for a
`Repository` whose write failed.

**Guidance text.** The guidance SHALL contain, in this order:

1. A state line with the `name` and `id` of the `Repository`, its
   `verification_state`, and its `verification_reason`.
2. The mode statement of PLAT-DATA-45 ("Mode"): in `observe`, that verification is not
   enforced on this instance and the values of `enforce_would_block`; in `enforce`, what
   the state blocks, and `pending_expires_at` for a `Pending` registration.
3. The content of the guidance kind of PLAT-DATA-45 ("Guidance kind"). For the kind
   Verified it SHALL list the owners and `verified_commit_sha`, and the view link and
   the edit link of PLAT-DATA-45 ("View link") when it gives them. For the kinds Add
   the file and Change the file it SHALL write the file content or the entry, and the
   new-file link, the edit link, and the view link that PLAT-DATA-45 gives the kind,
   exactly as PLAT-DATA-45 defines them.
4. The open pull request of PLAT-DATA-45 ("Pull request"), when `pull_request` is not
   `null`.
5. The last check of PLAT-DATA-45 ("Last check"), for a registration that is not
   `Superseded` or `Expired` and has a non-empty `instance_url`: a line that starts
   with `Last check:` and gives `last_checked_at` in RFC 3339 form, or says that
   HyperShell has not checked the repository yet. For `ForgeUnavailable` and
   `ForgeCredentialRejected` the following lines SHALL give the reason,
   `last_check_message`, that the state and the reason come from the last check that
   read the repository, and that HyperShell tries again at the next check; for
   `ForgeCredentialRejected` also that the forge rejected the HyperShell forge
   credential and that a platform operator needs to replace it. While a verification
   request is unanswered (PLAT-DATA-43), a line SHALL say that HyperShell has not
   answered the request of `verification_requested_at` yet.
6. For a `Pending` or `Unverified` registration with a non-empty `instance_url`, the
   command `hsctl verify repository <id>`, and that verification can otherwise take up
   to one hour after the file is committed.

`hsctl` SHALL write the file content and the entry as their exact lines, each one on
its own line with no prefix or indentation added, between an empty line before and
after, so that a user can copy them unchanged. It SHALL write each link on its own
line with nothing else on that line. It SHALL write the pull request `title` and
`author`, and `last_check_message`, with the character replacement of PLAT-DATA-45
("Pull request").

`hsctl` SHALL take the username of the signed-in user for PLAT-DATA-45 ("Owners of the
entry") from the `preferred_username` claim of the stored token, as `hsctl whoami`
does. When there is no such claim and the entry needs it, `hsctl` SHALL write the
guidance kind Hidden, because it cannot complete the file content. The entry needs it
only for a registration with no `owners` and no `registrant`
(`data-model.transitional.spec.md`, PLAT-DATT-01). The browser build of `hsctl` has no
stored token (`hsctl-browser-build.spec.md`, CLI-WASM-04), so it applies the same rule:
it writes the guidance kind Hidden only for such a registration, and the full guidance
for every other one (resolved gap of the spec review of #1348, source CLI-RVER-01 and
CLI-WASM-04).

**Not found.** When `hsctl get repository <id>` gets `404 Not Found`, it SHALL write to
standard error an error that says that the repository registration `<id>` was not
found, SHALL write nothing to standard output and no guidance, and SHALL exit with a
non-zero status. The API server returns the same `404` for an ID that names no
`Repository` and for a registration that is not visible to the caller
(`data-model.spec.md`, PLAT-DATA-41, "Visible registrations"), so the error SHALL be the
same for both and SHALL NOT say that the registration exists.

The guidance SHALL NOT change the exit status: `hsctl get repository` and `hsctl
apply` SHALL exit `0` for a `Repository` in any state when the request succeeded. In
the verification mode `observe`, no line of the guidance SHALL start with `Error` or
`Warning`.

#### Scenario: CLI-RVER-01.01 -- apply shows the file and the link for a new registration

- GIVEN user-a applies a `Repository` manifest for `https://github.com/acme/app`, and the API server returns the `Pending` `Repository` R1 of PLAT-DATA-45.01
- WHEN `hsctl apply -f repository.yaml` runs with the text output
- THEN standard output SHALL contain the result line of R1, then the state line `Pending` with `AwaitingProof`
- AND it SHALL contain the file content of PLAT-DATA-45.01 as its exact lines, and the new-file link of PLAT-DATA-45.01 on its own line
- AND it SHALL contain `hsctl verify repository <R1 id>`
- AND the command SHALL exit `0`

#### Scenario: CLI-RVER-01.02 -- get keeps standard output machine-readable

- GIVEN the `Pending` `Repository` R1 of user-a
- WHEN user-a runs `hsctl get repository <R1 id> | jq .verification_state`
- THEN `jq` SHALL print `"Pending"`
- AND the guidance SHALL be written to standard error

#### Scenario: CLI-RVER-01.03 -- apply with JSON output writes the guidance to standard error

- GIVEN user-a applies a `Repository` manifest, and the API server returns a `Pending` `Repository`
- WHEN `hsctl apply -f repository.yaml -o json` runs
- THEN standard output SHALL be one JSON document
- AND the guidance SHALL be written to standard error

#### Scenario: CLI-RVER-01.04 -- Another user sees the state but not the file

- GIVEN the `Pending` `Repository` R1 of user-a
- WHEN a `platform:admin` who is not the registrant runs `hsctl get repository <R1 id>`, and the representation has no `challenge`
- THEN the guidance SHALL show the state line and say that only the registrant and the owners see the file content
- AND it SHALL contain no file content, no entry, and no link

#### Scenario: CLI-RVER-01.05 -- Observe shows the guidance as advisory

- GIVEN an instance in the verification mode `observe`, and the `Pending` `Repository` R1 with `enforce_would_block` `[repository_not_verified]`
- WHEN the registrant runs `hsctl get repository <R1 id>`
- THEN the guidance SHALL say that verification is not enforced on this instance, and that `enforce` would block `repository_not_verified`
- AND no line SHALL start with `Error` or `Warning`, and the command SHALL exit `0`

#### Scenario: CLI-RVER-01.06 -- A pull request title cannot control the terminal

- GIVEN the `Pending` `Repository` R1 whose `pull_request` has `number` `42` and a `title` that contains U+001B `[2J` and U+202E
- WHEN the registrant runs `hsctl get repository <R1 id>`
- THEN the guidance SHALL show pull request 42 with the link `pull_request.url`
- AND it SHALL write U+FFFD in place of U+001B and U+202E, and SHALL write no other character of the title as a control character

#### Scenario: CLI-RVER-01.07 -- No username only hides a registration from before verification

- GIVEN `hsctl` with no `preferred_username`, as in the browser build (CLI-WASM-04)
- AND the `Pending` `Repository` R1 with `registrant` `user-a` and a `challenge`, and the `Pending` `Repository` R2 with an empty `registrant`, empty `owners`, and a `challenge` (PLAT-DATT-01)
- WHEN user-a runs `hsctl get repository` for R1, and a `platform:admin` runs it for R2
- THEN the guidance of R1 SHALL have the file content with the owner `user-a`
- AND the guidance of R2 SHALL be the guidance kind Hidden, with no file content and no link

#### Scenario: CLI-RVER-01.08 -- A registration that the user cannot see is not found

- GIVEN the `Pending` `Repository` R1 of user-a
- WHEN user-b, a `gateway:creator` who is not an owner of R1, runs `hsctl get repository <R1 id>`, and the API server returns `404 Not Found`
- THEN standard error SHALL say that the repository registration `<R1 id>` was not found
- AND standard output SHALL be empty, and no guidance SHALL be written
- AND the command SHALL exit with a non-zero status
- AND the error for an ID that names no `Repository` SHALL be the same, apart from the ID

#### Scenario: CLI-RVER-01.09 -- A failed check is shown with the time of the check

- GIVEN an instance in the verification mode `observe`, and the `Pending` `Repository` R1 of PLAT-DATA-45.09
- WHEN user-a runs `hsctl get repository <R1 id>`
- THEN standard output SHALL be the JSON object of R1, with `last_checked_at`, `last_check_reason`, and `last_check_message`
- AND the guidance on standard error SHALL have the line `Last check: 2026-12-14T20:54:02Z` (in the form of `last_checked_at`), followed by lines that say HyperShell could not read the repository, give `last_check_message`, say that the forge rejected the HyperShell forge credential, and say that HyperShell tries again at the next check
- AND the guidance SHALL still contain the file content and the new-file link of the guidance kind Add the file
- AND no line SHALL start with `Error` or `Warning`, and the command SHALL exit `0`

### Requirement: CLI-RVER-02 -- Verification Request Command

`hsctl` SHALL have the command `hsctl verify repository <id>` (alias `hsctl verify
repositories <id>`). It SHALL send `POST /api/hypershell/ext/repositories/{id}/verify`
with an empty body (PLAT-DATA-43). `verify` is a hand-written top-level verb, as
`disable` and `enable` are; the generated parent command files SHALL NOT be edited for
it (CLI-EXT-01). The browser build of `hsctl` SHALL have the same command
(`hsctl-browser-build.spec.md`), and the web console's bounded terminal command paths
SHALL include `verify repository` (`web-console/hsctl-browser-terminal.spec.md`,
WEB-TERM-13).

The command SHALL handle each response of PLAT-DATA-43 as follows:

| Response | Standard output | Standard error | Exit status |
| --- | --- | --- | --- |
| `202 Accepted` | The JSON object of the `Repository` | That the verification was requested, that the result appears in the `Repository` within seconds, also when HyperShell cannot read the repository (the last check of PLAT-DATA-45), the command `hsctl get repository <id>`, and that verification can otherwise take up to one hour after the file is committed | `0` |
| `429 Too Many Requests` (`repository_verify_rate_limited`) | Nothing | When the next request is possible, as the whole seconds of the `Retry-After` header, or 60 seconds when the header is absent or not a non-negative integer | Non-zero |
| `409 Conflict` (`repository_registration_closed`) | Nothing | That the registration is `Superseded` or `Expired` and cannot verify, and that a new registration is needed | Non-zero |
| `503 Service Unavailable` (`repository_verification_unavailable`) | Nothing | That verification is disabled on this instance | Non-zero |
| `403 Forbidden` | Nothing | A denied operation (`pkg/apierror`): only the registrant, an owner, or a platform admin may request a verification | Non-zero |
| `404 Not Found` | Nothing | That no `Repository` has the ID | Non-zero |
| Any other response | Nothing | The status and the API error `reason` | Non-zero |

A `409` or `503` whose API error code is not the one in its row, for example a `503`
from a router while the API server restarts, is "Any other response". Each error
message SHALL name the API error code when the response has one. A failure to write the
standard error note of a `202` SHALL NOT change its exit status `0`, because the
request was accepted.

#### Scenario: CLI-RVER-02.01 -- The registrant requests a verification

- GIVEN the `Pending` `Repository` R1 of user-a
- WHEN user-a runs `hsctl verify repository <R1 id>` and the API server returns `202 Accepted`
- THEN standard output SHALL be the JSON object of R1
- AND standard error SHALL say that the verification was requested and that it can otherwise take up to one hour after the file is committed
- AND the command SHALL exit `0`

#### Scenario: CLI-RVER-02.02 -- A second request within a minute shows when to try again

- GIVEN the `Pending` `Repository` R1, and an accepted verification request 20 seconds ago
- WHEN its registrant runs `hsctl verify repository <R1 id>` and the API server returns `429` with `Retry-After` `40`
- THEN standard error SHALL say that the next check is possible in 40 seconds
- AND the command SHALL exit with a non-zero status

#### Scenario: CLI-RVER-02.03 -- A closed registration and a disabled instance

- GIVEN the `Expired` `Repository` R1, and an instance without `HYPERSHELL_INSTANCE_URL` with the `Pending` `Repository` R2
- WHEN the registrant of each one runs `hsctl verify repository`
- THEN for R1 standard error SHALL say that the registration cannot verify and that a new registration is needed, and name `repository_registration_closed`
- AND for R2 it SHALL say that verification is disabled on this instance, and name `repository_verification_unavailable`
- AND each command SHALL exit with a non-zero status

#### Scenario: CLI-RVER-02.04 -- Another user cannot request a verification

- GIVEN the `Pending` `Repository` R1 of user-a
- WHEN user-b, a `gateway:creator`, runs `hsctl verify repository <R1 id>`
- THEN the command SHALL report a denied operation that names who may request a verification
- AND it SHALL exit with a non-zero status

#### Scenario: CLI-RVER-02.05 -- A 503 that is not the API server's refusal

- GIVEN the `Pending` `Repository` R1 of user-a
- WHEN user-a runs `hsctl verify repository <R1 id>` and a router returns `503` with a body that has no API error code
- THEN standard error SHALL name the status `503` and the body
- AND it SHALL NOT say that verification is disabled on this instance, and SHALL NOT name `repository_verification_unavailable`
- AND the command SHALL exit with a non-zero status

### Requirement: CLI-RVER-03 -- CITrust and an Unregistered Repository

When `hsctl create ciTrust`, or `hsctl apply` for a `CITrust`, gets `400 Bad Request`
whose `reason` starts with `repository_not_registered:` (PLAT-DATA-42), `hsctl` SHALL
report an error that:

- names the repository of the trust's subject and the code
  `repository_not_registered`;
- says that a `CITrust` on this instance needs a `Verified` `Repository` registration
  of that repository;
- gives the steps: `hsctl list repositories` shows the registrations that the user
  registered or owns, and their state; when none exists, `hsctl register repository <url>` (CLI-RVER-06)
  registers the repository; a maintainer commits the file that `hsctl get repository
  <id>` shows (CLI-RVER-01); `hsctl verify repository <id>` requests the check
  (CLI-RVER-02); then the trust is created again.

The command SHALL exit with a non-zero status. `hsctl apply` SHALL report the error for
that `CITrust` and continue with the other resources, as for any failed resource.

In the verification mode `observe`, the API server accepts such a write (PLAT-DATA-44).
When `hsctl create ciTrust` or `hsctl apply` writes a `CITrust` whose response has a
non-empty `enforce_would_block`, `hsctl` SHALL write an advisory to standard error: it
SHALL say that the rule is not enforced on this instance, name each value of
`enforce_would_block` (`repository_not_registered` or `repository_not_verified`), say
that on an instance in `enforce` the write or the CI token broker would refuse the
trust, and give the steps above. It SHALL NOT present the advisory as an error, and the
command SHALL exit `0` when the write succeeded.

A `CITrust` carries `enforce_would_block` in both modes (PLAT-DATA-42), so `hsctl` SHALL
say that the rule is not enforced only when it knows the instance is in `observe`: a
successful create whose `enforce_would_block` has `repository_not_registered` (`enforce`
refuses that create), or a `verification_mode` of `observe` read from the
`registered_repository_id`. A get of the `registered_repository_id` that returns `404`,
because that registration is not visible to the user (PLAT-DATA-41), leaves the mode not
known. An update that keeps `repository_not_registered` succeeds in
`enforce` too (PLAT-DATA-42.04), so for an update, or when the mode is not known, `hsctl`
SHALL write a note that names the blocked values and the steps and claims neither mode.
When `enforce_would_block` has `repository_not_registered`, the advisory or note SHALL
give the steps to register the repository and SHALL NOT name the
`registered_repository_id`: a trust whose stored registration was deleted keeps that ID
and reads as `repository_not_registered` (PLAT-DATA-42), and that registration can no
longer be read or verified.

#### Scenario: CLI-RVER-03.01 -- A refused trust explains how to register and verify

- GIVEN an instance in the verification mode `enforce`, and no `Verified` `Repository` for `acme/app`
- WHEN user-a runs `hsctl create ciTrust --repository acme/app` with a `github` `CIProvider`, and the API server returns `400` whose `reason` starts with `repository_not_registered:`
- THEN the error SHALL name `acme/app` and `repository_not_registered`
- AND it SHALL name `hsctl list repositories`, `hsctl register repository <url>`, `hsctl get repository <id>`, and `hsctl verify repository <id>` as the steps
- AND the command SHALL exit with a non-zero status

#### Scenario: CLI-RVER-03.02 -- Observe accepts the trust with an advisory

- GIVEN an instance in the verification mode `observe`, and no `Verified` `Repository` for `acme/app`
- WHEN user-a runs `hsctl create ciTrust --repository acme/app` and the API server returns the trust with `enforce_would_block` `[repository_not_registered]`
- THEN standard output SHALL be the created trust
- AND standard error SHALL say that the rule is not enforced on this instance and that `enforce` would refuse the trust, and give the steps
- AND the command SHALL exit `0`

#### Scenario: CLI-RVER-03.03 -- An update in enforce claims no mode

- GIVEN an instance in the verification mode `enforce`, and a `CITrust` stored before the rule, with no `registered_repository_id`
- WHEN user-a runs `hsctl apply -f` with a manifest that changes only its `role`, and the API server returns the updated trust with `enforce_would_block` `[repository_not_registered]`
- THEN standard error SHALL name `repository_not_registered` and give the steps
- AND it SHALL NOT say that the rule is not enforced on this instance
- AND the command SHALL exit `0`

#### Scenario: CLI-RVER-03.04 -- A trust whose registration was deleted does not name it

- GIVEN a `CITrust` whose `registered_repository_id` names the deleted `Repository` R1, so that it reads with `enforce_would_block` `[repository_not_registered]`
- WHEN user-a runs `hsctl apply -f` with a manifest that changes only its `role`
- THEN standard error SHALL name `repository_not_registered` and give the steps to register the repository
- AND it SHALL NOT name R1, `hsctl get repository R1`, or `hsctl verify repository R1`
- AND the command SHALL exit `0`

### Requirement: CLI-RVER-04 -- Verification State in the Repository List

The default columns of `hsctl list repositories` SHALL be `id`, `name`, `url`,
`provider`, `verification_state`, `verification_reason`, `status`, and `created_at`,
so that a user sees which registrations still need a proof. The `--columns` flag SHALL
still select other fields. The table SHALL NOT have a `challenge` column by default. The
table SHALL show the rows that the API server returns, which are only the registrations
visible to the user (PLAT-DATA-41), and `hsctl` SHALL NOT filter them further.

#### Scenario: CLI-RVER-04.01 -- The list shows the state of each registration

- GIVEN the `Pending` `Repository` R1 with `verification_reason` `RegistrationFileMissing`, and the `Verified` `Repository` R2
- WHEN user-a, the registrant of R1 and R2, runs `hsctl list repositories`
- THEN the table SHALL show `Pending` and `RegistrationFileMissing` for R1, and `Verified` and `Verified` for R2

### Requirement: CLI-RVER-05 -- Verification

The CLI unit tests SHALL cover, against a fake API server:

- the guidance builder against every shared golden case of PLAT-DATA-45 ("Golden
  cases");
- the guidance of `hsctl get repository` and `hsctl apply` for each guidance kind of
  PLAT-DATA-45, in `observe` and in `enforce`, with and without `challenge`, and with
  and without `pull_request`, including the character replacement of the pull request
  title and author;
- the last check line for each `last_check_reason` of PLAT-DATA-38, for a `null`
  `last_checked_at`, and for an unanswered verification request, including the
  character replacement of `last_check_message`;
- standard output of `hsctl get repository` and of `hsctl apply -o json` as one JSON
  document;
- the not-found error of `hsctl get repository` for a `404` (CLI-RVER-01, "Not found");
- each response row of CLI-RVER-02;
- the `repository_not_registered` error and the `observe` advisory of CLI-RVER-03;
- the default columns of CLI-RVER-04; and
- the argument check, the normalized URL and the default name, the request body, the
  guidance on standard error, and each response row of CLI-RVER-06.

The command tree tests SHALL show that `hsctl verify repository` and `hsctl register
repository` exist in the native and the browser builds with no tree drift
(`hsctl-browser-build.spec.md`, CLI-WASM-01).

#### Scenario: CLI-RVER-05.01 -- The CLI tests pass

- GIVEN the CLI test suite
- WHEN `cd components/cli && go test ./...` runs
- THEN the tests of this specification SHALL pass, each with a `Verifies:` marker that names its CLI-RVER or PLAT-DATA-45 ID

### Requirement: CLI-RVER-06 -- Register Command

`hsctl` SHALL have the command `hsctl register repository <url>` (alias `hsctl register
repositories <url>`), with the optional flag `--name`. It creates a `Repository`
registration with one request, as the web console's register form does
(`web-console/repository-registrations.spec.md`, WEB-REPO-12), so that a user does not
need to write a `Repository` manifest. `register` is a hand-written top-level verb, as
`verify` is; the generated parent command files SHALL NOT be edited for it
(CLI-EXT-01). The browser build of `hsctl` SHALL have the same command
(`hsctl-browser-build.spec.md`, CLI-WASM-01), and the web console's bounded terminal
command paths SHALL include `register repository` (WEB-TERM-13).

Before it sends a request, `hsctl` SHALL check that `<url>` is one of the accepted URL
forms of PLAT-DATA-10 ("Accepted URL forms"). For any other value it SHALL exit with a
non-zero status and a message that names the accepted forms, and SHALL send no request.
It SHALL NOT refuse a host other than `github.com` itself, because the API server decides
by the verification mode (PLAT-DATA-37, "Accepted host").

The command SHALL send `POST /api/hypershell/ext/repositories` with:

| Field | Value |
| --- | --- |
| `url` | `<url>`, normalized as PLAT-DATA-10 ("Normalized URL") defines |
| `name` | The value of `--name`, trimmed; when `--name` is absent or empty after trimming, the repository path of the normalized `url`, without the leading `/` (for example `acme/app`) |
| `provider` | `github` |

The request SHALL NOT contain `secret_source_id`, `default_branch`, or `import_path`; a
user who needs them uses `hsctl apply` with a `Repository` manifest.

The command SHALL handle each response as follows. Each error message SHALL name the
API error code when the response has one.

| Response | Standard output | Standard error | Exit status |
| --- | --- | --- | --- |
| `201 Created` | The JSON object of the created `Repository` | The guidance of CLI-RVER-01 for the created `Repository`, as `hsctl get repository` writes it | `0` |
| `400` `repository_not_public` | Nothing | That the repository is not public on GitHub, or cannot be read without signing in, and that only a public repository can be registered on this instance | Non-zero |
| `400` `repository_url_not_canonical` | Nothing | That the repository has moved, and the command `hsctl register repository <canonical url>` with the URL that the `reason` names, when it names one | Non-zero |
| `400` `repository_host_not_supported` | Nothing | That only repositories on `github.com` can be registered on this instance | Non-zero |
| `409` `repository_url_conflict` | Nothing | That the repository already has a `Verified` registration, so it cannot be registered again, that `hsctl list repositories` lists it when the user registered or owns it, and that only its registrant, its owners, and platform admins see it (PLAT-DATA-41) | Non-zero |
| `429` `repository_pending_limit` | Nothing | That the user already holds the most `Pending` registrations that are allowed (PLAT-DATA-38), and must delete one or verify it first | Non-zero |
| `503` `forge_unavailable` | Nothing | That GitHub did not answer the check that the repository is public, and to try again later | Non-zero |
| `403 Forbidden` | Nothing | A denied operation (`pkg/apierror`): gateway creators and platform admins register repositories | Non-zero |
| Any other response | Nothing | The status and the API error `reason` | Non-zero |
| No response (a network failure or a timeout) | Nothing | The error of the `hsctl` transport, and that the registration may have been created and `hsctl list repositories` shows it | Non-zero |

A `400`, `409`, `429`, or `503` whose API error code is not the one in its row is "Any
other response". In the verification mode `observe`, the API server creates a
registration for each request that it would refuse in `enforce` (PLAT-DATA-37.11); the
command SHALL exit `0` for it, and its guidance shows the reason (CLI-RVER-01). A
failure to write the guidance SHALL NOT change the exit status `0`, because the
registration was created.

When the create gets no complete response, the command SHALL use the existing `hsctl`
transport error handling: it writes the error to standard error and nothing to standard
output, and exits with a non-zero status. Because the API server may have created the
registration, the message SHALL say that the registration may have been created and
that `hsctl list repositories` shows it, as the no-response row of WEB-REPO-13 does.
Source: resolved gap of the spec review of issue #1411, from the "Any other response"
row of this table, `pkg/apierror`, and WEB-REPO-13.

#### Scenario: CLI-RVER-06.01 -- The registrant registers a repository and gets the guidance

- GIVEN user-a with `gateway:creator`, and the API server returns `201 Created` with the `Pending` `Repository` R1 of PLAT-DATA-45.01
- WHEN user-a runs `hsctl register repository git@github.com:acme/app.git`
- THEN the request SHALL have `url` `https://github.com/acme/app`, `name` `acme/app`, and `provider` `github`
- AND standard output SHALL be the JSON object of R1
- AND standard error SHALL contain the file content and the new-file link of PLAT-DATA-45.01, and `hsctl verify repository <R1 id>`
- AND the command SHALL exit `0`

#### Scenario: CLI-RVER-06.02 -- A name and an invalid URL

- GIVEN user-a with `gateway:creator`
- WHEN user-a runs `hsctl register repository https://github.com/acme/app --name "App repo"`
- THEN the request SHALL have `name` `App repo`
- AND when user-a runs `hsctl register repository https://github.com/acme`, the command SHALL name the accepted URL forms, send no request, and exit with a non-zero status

#### Scenario: CLI-RVER-06.03 -- A moved repository names the command with its current URL

- GIVEN an instance in the verification mode `enforce`
- WHEN user-a runs `hsctl register repository https://github.com/acme/old`, and the API server returns `400` whose `reason` is `repository_url_not_canonical: https://github.com/acme/old: register the canonical url https://github.com/acme/new`
- THEN standard error SHALL name `repository_url_not_canonical` and contain `hsctl register repository https://github.com/acme/new`
- AND standard output SHALL be empty, and the command SHALL exit with a non-zero status

#### Scenario: CLI-RVER-06.04 -- A verified repository cannot be registered again

- GIVEN a `Verified` `Repository` for `https://github.com/acme/tools`
- WHEN user-a runs `hsctl register repository https://github.com/acme/tools`, and the API server returns `409` whose `reason` starts with `repository_url_conflict:`
- THEN standard error SHALL say that the repository already has a verified registration, name `repository_url_conflict`, and name `hsctl list repositories`
- AND standard error SHALL say that only the registrant, the owners, and platform admins see that registration, because the `409` names nothing of it and it need not be visible to user-a (PLAT-DATA-10.11, PLAT-DATA-41)
- AND the command SHALL exit with a non-zero status

#### Scenario: CLI-RVER-06.05 -- No response says that the registration may exist

- GIVEN user-a with `gateway:creator`
- WHEN user-a runs `hsctl register repository https://github.com/acme/app`, and the connection closes before a response comes
- THEN standard error SHALL say that the registration may have been created, and name `hsctl list repositories`
- AND standard output SHALL be empty, and the command SHALL exit with a non-zero status
