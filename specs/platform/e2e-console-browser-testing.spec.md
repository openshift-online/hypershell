# Playwright console end-to-end testing

**Status:** Implemented
**Upstream:** [Playwright](https://playwright.dev/)

## Purpose

The deployed HyperShell web console and per-gateway OpenShell console are tested
as a user experiences them. Browser behavior is implemented in TypeScript with
Playwright. Bash may discover cluster routes and launch the suite, but it must
not implement browser interactions or assertions.

## Architecture

- `tests/e2e/e2e-console.sh` is a thin Kind/OpenShift infrastructure adapter. It
  selects the existing driver, discovers `E2E_CONSOLE_URL`, and launches the
  Playwright test.
- `components/web-console/playwright.live.config.ts` configures live-cluster
  Chromium, HTTPS handling, retries, traces, screenshots, videos, and reports.
- `components/web-console/e2e-live/console/` owns the user journey, split by
  feature into Playwright projects (see "Test layout" below).
- `components/web-console/e2e-live/support/` holds the settings read from the
  `E2E_*` variables and the helpers the console files share.
- `components/web-console/e2e-live/directory-picker.ts` picks a person in a
  directory picker, searching again when the directory briefly returns no one;
  `e2e/directory-picker.spec.ts` tests it. The helper passes only after it
  selects the one option for that person; it has no other way to pass. When
  that option does not appear within its bounded wait, the failure message
  SHALL say what the picker showed on the last search: the people it listed,
  its loading or no-results state, its error alert, or the locator error (for
  example, more than one option for the person). A search that showed the
  person but could not select the option SHALL fail with that cause rather
  than be counted as a search that showed no one.
- Playwright and Chromium use the versions already pinned by the web-console
  workspace. There is no second browser CLI. Container mode (below) uses the
  Playwright image whose tag matches that pinned version, so its Chromium is
  the same revision.
- `tests/e2e/e2e-console-container.sh` is the container-mode launcher. Like
  `e2e-console.sh`, it only prepares the environment and starts the same
  Playwright test.

## User-facing locator policy

Browser interactions must use Playwright's user-facing locators, in this order:

1. `getByRole` with an accessible name
2. `getByLabel`
3. `getByText` for visible content

Tests must not interact through CSS/XPath selectors, raw DOM evaluation,
generated element references, or `data-testid`. An inaccessible control is a
product accessibility defect, not a reason for the e2e suite to bypass the
user-facing interface.

## Test layout

The console journey runs as three Playwright projects in
`playwright.live.config.ts`:

- `console-setup` (`console/gateway.setup.ts`) signs in and provisions the
  gateway the feature files share, then waits until it is running (steps 1, 3,
  and 4).
- `console` runs one file per feature against that gateway:
  - `console/gateway.live.spec.ts`: steps 2, 5, 6, and 7
  - `console/user-access.live.spec.ts`: steps 8 to 11
  - `console/platform-service-accounts.live.spec.ts`: steps 12 to 23
- `console-teardown` (`console/gateway.teardown.ts`) deletes the gateway
  (steps 24 and 25). It runs after the feature files even when they fail.

`console` depends on `console-setup`, so running the project, one of its
files, or a `--grep` selection also runs setup and teardown. A failure in one
feature file does not skip the others. Tests inside a file that build on each
other run serially, and the suite uses one worker, because the files share one
gateway and its access list. The setup passes only the gateway's id and name
to the other projects, in a temporary file for the run
(`HYPERSHELL_E2E_LIVE_STATE_FILE`, set by the configuration); no session or
secret is written. The `tracing` project (`tracing.live.spec.ts`) is separate.

## Required journey

The suite must:

1. Log in through Keycloak and verify the BFF session identity.
2. In long mode, submit the empty provisioning form and observe its validation.
3. Provision a uniquely named gateway and select the Kind option under Local development when offered.
4. Wait for the API-reported `Running` phase and verify the rendered status.
5. Wait for the published console address and verify the accessible console link.
6. Log into the per-gateway console and verify its workspaces view is usable.
7. Verify the local placement choice and external CLI documentation link.
8. As the gateway owner, open the **User access** tab, use **Add users** to
   find the second realm user (`E2E_DEV_USERNAME`, default `developer`), grant
   the `user` role, and verify the user appears in the access list with that
   role (GTW-ACC-03, GTW-ACC-04.01, GTW-ACC-04.02, GTW-ACC-09.01).
9. As that user (who now holds only `openshell-user`), sign in to the
   per-gateway console in a new browser context. Verify that the workspaces
   view opens, that the console does not show its unentitled page ("Your
   account has no OpenShell role"), and that an admin-only page sends the user
   back to the workspaces view (OSG-CON-10.01). Sign in again until the role
   is in the token, because the control plane writes the Keycloak role after
   the grant.
10. In long mode, change that user's role to admin and then remove the user,
    verifying the list after each step (GTW-ACC-05.01, GTW-ACC-06.01).
11. In long mode, search the **Add users** picker for an unknown name and verify
    it shows no matching users and cannot submit (GTW-ACC-04.06).
12. On the **Platform service accounts** page, create a uniquely named account,
    verify the one-time secret dialog shows the client ID the API returned, and
    wait until the account is `ready` and the list shows it as Ready
    (WEB-PSA-09.01, WEB-PSA-11, PLAT-PSA-01).
13. Edit the account's description and cost center and verify the success
    toast and the new values on the Details tab (WEB-PSA-12).
14. Regenerate the account's secret: verify the confirmation warns that the
    current secret stops working, and that the new-secret dialog shows the same
    client ID and says the previous secret stopped working (WEB-PSA-13.01,
    WEB-PSA-13.02, WEB-PSA-11.04). Later steps use the new secret.
15. Wait until the account's owner directory search returns the second realm
    user (`E2E_DIRECTORY_TIMEOUT`). Then, on the **Owners** tab, find that user
    in the **Add owner** picker and add the user as an owner, verify the toast
    and the owner row, then remove that owner and verify the row is gone
    (WEB-PSA-18, WEB-PSA-19, PLAT-PSA-21). The user SHALL be chosen in the
    picker; the test SHALL NOT add the owner through the API.
16. On the gateway's **User access** tab, open **Grant access**, choose
    **Platform service account**, paste the account's client ID, verify the
    finder reports the account as found, and grant the `user` role. Verify the
    row shows the account name, the **Service account** marker, the client ID,
    and the User role (WEB-ACC-02.02, WEB-ACC-12.02, WEB-ACC-13.01).
17. Filter the access table by type: **Platform service accounts** shows the
    account row and not the owner row, **People** shows the owner row and not
    the account row, and **All types** shows both.
18. Change the account's gateway role to Admin and then to Owner, verifying the
    role control after each change (WEB-ACC-05).
19. Remove that access, verify the confirmation names the account as a platform
    service account, and verify the row is gone (WEB-ACC-06.02).
20. In **Grant access**, paste a well-formed client ID that no account has and
    verify the finder says no account has it and Grant access stays disabled
    (WEB-ACC-12.04).
21. Disable the account and verify the toast, the `disabled` status, and the
    disabled alert on the detail page. Verify that **Grant access** finds the
    account but reports it as disabled and keeps Grant access disabled. Enable
    the account and wait until it is `ready` (WEB-PSA-14, WEB-ACC-12).
22. As the account, with its own client credentials, get a management token
    and create a gateway through the API server (`E2E_API_URL`), so the account
    is that gateway's only owner. Choose **Delete** for the account and verify
    the blocked dialog: it names the gateway, says the account is its only
    owner, and offers no delete action (WEB-PSA-15.01, PLAT-PSA-13). Then
    delete that gateway as the platform admin and wait until it is gone. The
    account's requests run in a fresh browser context from pages on the
    Keycloak and API server origins: the console BFF replaces any bearer token
    with the session's, and the browser resolves the `*.localhost` hosts in
    both host and container mode. This setup is the only place the suite calls
    an API from page script; UI interactions still follow the locator policy.
23. Delete the account from its row actions on the **Platform service
    accounts** page and verify the API no longer returns it (WEB-PSA-15.03).
24. Delete the gateway through the visible actions menu.
25. Best-effort delete through the authenticated BFF if a prior assertion fails.
    The platform service accounts file always deletes the account's own gateway
    and then the account, because the account holds a live client secret.
    `console-teardown` deletes the shared gateway, which is kept when
    `E2E_SKIP_CLEANUP=1`.

Steps 12 to 23 run in both modes.

## Where browser tests belong

- Component behavior, states, and copy are covered by unit and component tests
  (Vitest and React Testing Library) next to the code.
- A new or changed end-to-end user flow in the web console SHALL get a test in
  this live suite (`components/web-console/e2e-live/`), which runs against a
  deployed environment with real authentication, API, and gateways.
- The mocked Playwright suite (`components/web-console/e2e/`, configured by
  `playwright.config.ts`) is for behavior that needs a real browser but no
  backend, such as routing, layout, and accessibility checks. It SHALL NOT be
  used to repeat a feature flow that the live suite or unit tests cover.
- There SHALL be no other Playwright configuration in the repository.

The existing distributed tracing test remains in the same Playwright live suite.

## Modes and configuration

- `E2E_MODE=short` runs the CI journey without extended form validation.
- `E2E_MODE=long` is the default and includes extended checks.
- `E2E_CONSOLE_URL` overrides route discovery.
- `E2E_OIDC_USERNAME` and `E2E_OIDC_PASSWORD` select the login identity.
- `E2E_DEV_USERNAME` is the second realm user granted access (default `developer`).
- `E2E_DEV_PASSWORD` is that user's password (default `developer`), used to
  sign in to the per-gateway console as a non-admin member.
- `E2E_DIRECTORY_TIMEOUT` is the seconds to wait for that user to appear in the
  directory search (default 420, longer than the 5 minute refresh interval).
- `E2E_GATEWAY_NAME` overrides the generated gateway name.
- `E2E_API_URL` is the HyperShell API server URL the platform service account
  calls directly. `e2e-console.sh` discovers it from the driver in host mode;
  the default is `https://api.hypershell.localhost` (Kind).
- `E2E_SERVICE_ACCOUNT_READY_TIMEOUT` is the seconds allowed for the platform
  service account to become `ready`, and later to be gone after it is deleted
  (default 180).
- `E2E_PROVISION_TIMEOUT` and `E2E_CONSOLE_READY_TIMEOUT` are seconds.
- `E2E_GATEWAY_VERSION_TIMEOUT` is the seconds allowed for the reconciled
  gateway runtime version to appear before the CLI documentation link is
  required.
- `E2E_BROWSER_PAGE_TIMEOUT_MS` bounds rendered-page assertions.
- `E2E_CONSOLE_ARTIFACT_DIR` selects Playwright's failure artifact directory.
- `E2E_VIDEO=on` keeps a video of every test in the artifact directory. By
  default a video is kept only for a failed test.
- `E2E_VIDEO_REEL` builds one video of the run in the artifact directory
  (`console-reel.webm`): for each test, in run order, a title card with the
  test name, its outcome, and its duration, then the test's video at reduced
  speed. `all` (or `on`) includes every test and turns on video for every test;
  `failed` includes only failed tests and uses the videos Playwright already
  keeps for them. `components/web-console/e2e-live/video-reel-reporter.ts`
  builds the reel when the run ends. It splices the recorded videos into one
  WebM file with `mediabunny` (a pinned dev dependency) without re-encoding
  them, and changes the speed by scaling frame timestamps. Only the title cards
  are recorded, with Playwright and Chromium, so building the reel takes
  seconds and needs no tool beyond the e2e prerequisites. When `CI` is set,
  only `failed` SHALL be honored; `all` SHALL be ignored. CI runs the console
  and tracing suites with `E2E_VIDEO_REEL=failed`, so the uploaded
  `e2e-console-artifacts` artifact of a failed run includes the reel.
- `E2E_VIDEO_REEL_SPEED` is the playback rate of the test videos in the reel
  (default `0.75`, above 0 and up to 4).
- Videos mark each click and fill with Playwright's action overlay
  (`video.show.actions`): a highlight on the element and the action's title,
  for 500 ms. Playwright holds each such action while its overlay shows, so the
  overlay adds that time to every click and fill whenever video is recorded.
  It SHALL be off when `CI` is set, so CI runs are not slowed.
  `E2E_VIDEO_SHOW_ACTIONS=off` turns it off locally.
- `E2E_SLOW_MO` is the pause in milliseconds before every browser action
  (Playwright's `slowMo`), so a video shows each step instead of skipping the
  frames between fast actions. It applies only when every test is recorded
  (`E2E_VIDEO=on`, `E2E_VIDEO_REEL=all`, or `E2E_RECORD_VIDEO=1`), defaults to
  `500` there, and `0` turns it off. It SHALL be ignored when `CI` is set.
- `E2E_TRACE=on` keeps a Playwright trace of every test in the artifact
  directory, for local debugging. It SHALL be ignored when `CI` is set, because
  a trace records session cookies, network bodies, and one-time secrets. By
  default a trace is kept only for a failed test.
- `E2E_SKIP_CLEANUP=1` preserves the gateway for investigation.
- `E2E_RECORD_VIDEO=1` records every test with its test title as an opening card.
- `E2E_LOCAL_KEYCLOAK_ORIGIN` enables the local-login hint for that Keycloak origin.
- `E2E_PLACEMENT_PROVIDER=ibm` selects the public IBM placement.
- `E2E_CONSOLE_CONTAINER=true` runs the suite in container mode (Kind only).
- `E2E_BROWSER_HOST_RESOLVER_RULES` passes Chromium a `--host-resolver-rules`
  value. Container mode sets it; it is unset otherwise.

## Live hub runner

`make e2e-console-video` runs `tests/e2e/run-live-hub-console.py`, which detects
hyp0, hyp1, or hyp2 from the
current Kubernetes context, checks prerequisites, and asks for confirmation.
It reuses the owner and member specified by `E2E_OIDC_USERNAME` and
`E2E_DEV_USERNAME`; environment-specified users must exist. Their passwords can
be supplied with `E2E_OIDC_PASSWORD` and `E2E_DEV_PASSWORD`, or entered at the
prompt. For each unset username variable, the runner prints the variable name,
generates a temporary local username and password, and displays the username.
The runner deletes users it creates on completion and preserves existing users. A newly created member can take several minutes to appear in the
directory. Recording is enabled by default for this runner; `E2E_RECORD_VIDEO=0`
disables it. When recording, ffmpeg combines the executed tests in
order as `<hub>-console-e2e.webm` in the artifact directory, even after a test
failure when recordings are available. The picker retries transient empty
searches with a bounded wait after the directory preflight succeeds.

## Container mode

`E2E_CONSOLE_CONTAINER=true make e2e-console` runs the suite inside the official
Playwright image (`mcr.microsoft.com/playwright:v<pinned version>-noble`) on the
container network of the Kind nodes (`kind`). It needs neither host port 443
forwarding nor Chromium's system libraries on the host. It is supported only
with the `kind` driver; `e2e-console.sh` SHALL refuse it with any other driver.

- The repository SHALL be mounted at its host path, and the workspace's own
  Playwright SHALL run the suite, so the test code and versions are the ones
  the host would use.
- The address of the cloud-provider-kind Envoy SHALL be read from the
  `hypershell-gw` Gateway status. Node-side requests (`page.request`) SHALL
  reach the console host through an `--add-host` entry for it.
- Chromium sends `*.localhost` names to loopback regardless of `/etc/hosts`, so
  the browser SHALL get `--host-resolver-rules=MAP *.localhost <Envoy address>`
  through `E2E_BROWSER_HOST_RESOLVER_RULES`. That covers the console, Keycloak,
  and the per-gateway OpenShell consoles.
- The container SHALL run as the invoking user (with `--userns=keep-id` on
  podman), so artifacts written to the mounted repository keep that ownership.
- Every `E2E_*` variable and `CI` SHALL be passed into the container.

## Commands

```shell
make e2e-console
make e2e-console-video
E2E_MODE=short make e2e-console
E2E_CONSOLE_CONTAINER=true make e2e-console
pnpm --filter @openshift-online/hypershell-web-console test:e2e:console:live
# One feature file (setup and teardown run too):
pnpm --filter @openshift-online/hypershell-web-console test:e2e:console:live platform-service-accounts
pnpm --filter @openshift-online/hypershell-web-console test:e2e:tracing:live
pnpm test:e2e:all
```

Kind requires the normal port 443 forwarding established by `make kind-up`,
except in container mode.
The root `test:e2e:all` script establishes Kind with Jaeger first and then runs
the mocked Chromium, live console, and live tracing suites sequentially.
CI runs the short console suite concurrently with the non-browser OpenShell e2e
suite, then runs live distributed-trace verification. Kind integration tests
that change the platform's Keycloak realm do not run while the console suite
runs (`e2e-testing.spec.md`, E2E-CORE-25.20).
