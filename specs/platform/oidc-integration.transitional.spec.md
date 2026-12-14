# Platform OIDC Integration Transitional Specification

**ID prefix:** SEC-OIDT
**Status:** Transitional
**Amends:** `oidc-integration.spec.md` (Session Cookies; SEC-OIDC-09)

> **Transitional.** Before the server-side session store (SEC-OIDC-13,
> HYPERSHELL-575), the web console BFF kept the OAuth tokens in two encrypted
> cookies, `session` and `session_tok`. Browsers that signed in to an earlier
> release can still send those cookies until their `Max-Age` ends. This file
> defines how the BFF expires them. It is not part of the desired end state.
>
> **Remove when:** on every HyperShell instance, the web console has run only
> releases that implement SEC-OIDC-13 for longer than that instance's
> `SESSION_TTL_SECONDS` (default 8 hours). Earlier releases set the legacy
> cookies with a `Max-Age` no longer than `SESSION_TTL_SECONDS`, so no browser
> can still hold one.
>
> **Check:** for each instance namespace, this command prints the time the
> oldest ReplicaSet that is still part of the rollout history was created.
> Confirm that its image implements SEC-OIDC-13 and that the time is earlier
> than now minus `SESSION_TTL_SECONDS`:
>
> ```shell
> kubectl -n <instance> get rs -l app=hypershell-web-console \
>   --sort-by=.metadata.creationTimestamp \
>   -o custom-columns=CREATED:.metadata.creationTimestamp,IMAGE:.spec.template.spec.containers[0].image
> ```
>
> **On removal:**
>
> 1. Delete this file and its `SEC-OIDT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the legacy cookie clearing code marked `SEC-OIDT-01` in
>    `components/web-console/bff/src/`.
> 4. Remove the sentence that links to this file from the Session Cookies
>    section of `oidc-integration.spec.md`.
> 5. Run `make check`. It fails on every `Verifies:` marker that still names a
>    `SEC-OIDT` ID. Delete those test cases.

## Purpose

Expire the encrypted session cookies of earlier BFF releases so that a browser
moves to the server-side session through the normal sign-in flow, without an
error and without a sign-in loop.

## Requirements

### Legacy compatibility: SEC-OIDT-01 -- Legacy Session Cookies Expire

When OIDC is enabled and a request carries a `session` or `session_tok` cookie,
the BFF SHALL ignore the cookie contents and SHALL NOT use them as evidence of
authentication. The response SHALL set each legacy cookie that the request
carried to an empty value with `Max-Age=0`, `Path=/`, `HttpOnly`, `Secure`, and
`SameSite=Lax`.

The BFF SHALL NOT convert a legacy cookie into a session store record. A
browser that has only legacy cookies has no session, so it follows the normal
re-authentication flow (SEC-OIDC-08). When the user still has an identity
provider session, that flow signs the user in again without a credential
prompt.

#### Scenario: SEC-OIDT-01.01 -- Navigation With Only Legacy Cookies

- GIVEN a browser that sends valid `session` and `session_tok` cookies from an earlier release
- AND no `hypershell_session` cookie
- WHEN it requests an application route
- THEN the BFF SHALL redirect to `/auth/login` with the route preserved as `return_to`
- AND the response SHALL expire both legacy cookies

#### Scenario: SEC-OIDT-01.02 -- API Request With Only Legacy Cookies

- GIVEN a browser that sends valid `session` and `session_tok` cookies from an earlier release
- AND no `hypershell_session` cookie
- WHEN it sends an `/api/*` request
- THEN the BFF SHALL respond with the 401 re-authentication signal
- AND the response SHALL expire both legacy cookies
- AND the request SHALL NOT be forwarded with a token from a legacy cookie

#### Scenario: SEC-OIDT-01.03 -- Legacy Cookies Next to a Current Session

- GIVEN a browser that sends a valid `hypershell_session` cookie and a leftover `session_tok` cookie
- WHEN it sends an `/api/*` request
- THEN the BFF SHALL serve the request with the session from the session store
- AND the response SHALL expire the `session_tok` cookie
