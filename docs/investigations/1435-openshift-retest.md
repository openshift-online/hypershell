# Managed service exposure on OpenShift, 15 December 2026

The second IBM 107 test exercised the stream monitor in d82e1da80 on
OpenShift 4.22.20. Keep hyp0 activation on hold pending a complete spoke test.

## Test boundary

Two Envoy replicas served an isolated Gateway through a new public IBM
load balancer. Both addresses were tested with a temporary wildcard under
apps.invalid and explicit address mappings. No public DNS records changed.
TCP relays connected the isolated OpenShift namespaces to the controller
test process and a local Kind cluster. The relays carried the original TLS
sessions. The managed OpenShell gateway, supervisor, sandbox, OAuth2 Proxy
and Keycloak ran locally. The controller used its real discovery, proxy
provisioning, authorization and stream code. The harness supplied route
readiness and public access decisions in place of hub synchronization.

## Revocation

Open a WebSocket to the exposed application, exchange messages every two
seconds, then change one condition at a time. Measure from the event to
the first observed close. These are individual observations, not bounds.

| Event | Time to close |
| --- | ---: |
| Withdraw route readiness after 24 seconds of successful traffic | 3 s |
| Change public access to protected | 1 s |
| Interrupt discovery renewal | 11 s |
| Suspend the controller process | 7 s |
| Delete the service through the OpenShell CLI | 2 s |
| Withdraw readiness during an authenticated browser session | 1.93 s |

The edge client negotiated X25519MLKEM768. The service became reachable
again after re-exposure and discovery. A healthy socket survived the old
experimental 12-second limit. No fixed socket lifetime was applied.

## Browser and identity

Chromium followed /allowed to /oauth2/start, a test Keycloak realm,
the exact /oauth2/callback and back to /allowed. Both public addresses
returned 200 from the real sandbox and supported authenticated WebSocket
echo. The session cookies used the __Host- prefix, Secure, HttpOnly, the
exact application host and path /. The sandbox received the user ID without
the cookie or authorization header. Withdrawal returned 404. Restoring
readiness recovered the session. Public access stripped the existing
session and a supplied identity header. Restoring protection and clearing
the session required login again.

One separate transition run returned 503 after callback around a backend
port-forward reconnect. The repeat passed. A raw HTTPRoute deletion during
teardown returned 500 after six seconds. This denied traffic but does not
establish a clean 404 for that failure mode. Controller withdrawal and raw
route deletion are different tests.

## Compatibility

The live gateway advertised the server-streaming WatchServiceRoutes method
over verified hybrid TLS using just the gateway CA. The tested amd64 Quay
manifest digests for v0.1.11-rhaiv.1 are listed below. Registry manifest
configuration digests matched the running containers.

| Image in quay.io/opendatahub | Manifest |
| --- | --- |
| odh-openshell-supervisor | sha256:9eab502ad5f4c117f16d64682de1c69e647e7453d0080d1fe430234ce4457aa0 |
| odh-openshell-sandbox | sha256:26ae56f3af00a79734d5f4212fc83f37bd37b4b9c30eaf847a6383e982ec215b |

This does not qualify automatic migration of mutable tags, multi-platform
indexes, other builds or driver overrides. The test installation used tags.
No existing gateway was changed or upgraded.

## Rollback and remaining release checks

All four temporary namespaces and the new IBM load balancer were removed.
The prior Gateway inventory, generations and addresses matched the baseline.
The existing spoke controller was ready. The pre-existing DNSReady=False
condition on the shared gateway remained.

Run the released candidate in an isolated managed spoke with native network
paths, real hub synchronization, wildcard DNS and trusted certificates,
and the RH SSO broker. Repeat opt-out and recovery through the API, UI and
CLI. Verify migration without upgrades, proxy cleanup, replica failure,
network isolation, certificate rotation and rollback before enabling hyp0.

## Changes that require another native retest

The earlier test realm used a local login. The revised application client
maps the Keycloak session's identity_provider note and the read-only rhatUUID
directory attribute to signed claims. Protected routes require the hyp0
broker alias hub and a directory ID. Verify the upstream Red Hat SSO session
on the parent broker as well. A realm-local account or Kubernetes login
must fail. Test with a real account and repeat the negative cases.

Only the OAuth2 Proxy route may issue cookies. The supervisor route removes
all Set-Cookie response headers. The request path also strips the entire
Cookie header. Applications cannot maintain their own cookie sessions through
this ingress. Test both policy modes and verify the effective Gateway filter.

Authorization now rechecks the supervisor pod UID, sandbox identity, owner
and address. Measure Kubernetes read load under concurrent requests. Test
IP reuse and re-provisioning while clients are connected. A supervisor
restart now requires an immutable manifest match and the same reviewed digest
at recovery. Test a stopped sandbox with changed configuration and verify
that no start occurs.

## Concurrent pod verification in Kind

A separate Kind v1.35.0 test called the controller's currentSupervisor check
against a real Kubernetes API with ready pause pods carrying supervisor
metadata. The client used 15 requests per second, burst 30 and a three-second
authorization deadline. Before grouping reads, two consecutive bursts of 100
checks for one pod accepted 73 and 45. Client throttling consumed the deadline.

The controller now groups callers by namespace and pod name before a GET
begins. Requests arriving during a GET wait for the next one. Each caller
checks its own expected UID, IP, gateway and sandbox against that result.
An API failure or stale UID denies access.

| Pods | Checks | Accepted | Pod GETs | Elapsed |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 100 simultaneous, twice | 200 | 2 | 7–8 ms per burst |
| 1 | 1,000 at 10 ms intervals | 1,000 | 182 | 10.37 s |
| 10 | 100 simultaneous, twice | 200 | 20 | 8–9 ms per burst |
| 10 | 1,000 at 10 ms intervals | 1,000 | 180 | 11.50 s |

These times include request scheduling. They exclude the browser, network
ingress, identity checks and competing discovery traffic. Distinct pods
still need distinct reads. Measure tail latency and discovery renewal under
mixed traffic on the target spoke before setting production capacity limits.

## Managed restart and recovery in Kind, 16 December UTC

The test used a disposable Kind v1.35.0 cluster, agent-sandbox v0.5.6, the
repository Helm chart in managed mode, v0.1.11-rhaiv.1 and the two immutable
manifests above. The test gateway used local mTLS. The gateway certificate
must cover the Kubernetes Service DNS name. Omitting that name initially
prevented the supervisor from connecting. Creating a fresh test gateway
with the correct SAN resolved this without changing verification.

1. Create a sandbox with a persistent workspace before enabling the listener.
   Write markers to /sandbox and /tmp. Record the sandbox ID, pod UIDs and
   image IDs. The controller reported one eligible supervisor.
2. Enable the application listener and mount temporary application TLS
   material. The gateway rolled. A stop attempted while the supervisor was
   reconnecting failed safely. Wait for the original supervisor to be ready.
3. Run the controller's restartOne and reconcileRestart against the live
   Kubernetes API and OpenShell gRPC service. Use a new process for each
   step. Discard the stop reply, confirm Stopped and replay restarting with
   permission to stop withdrawn. The result was starting. Both pods were
   gone and the workspace PVC was bound.
4. Supply a different reviewed digest. The controller refused the start
   and the sandbox stayed stopped. Replay with the original review. The
   operation moved through verifying to ready. The new supervisor had the
   listener. Both pod UIDs changed, the sandbox ID and image IDs matched,
   the workspace marker survived and the /tmp marker was gone.
5. Start a test HTTP server and run openshell service expose restart-test
   7070 web. The returned URL was https://nowkiw3vd4olsn6e.apps.invalid/.
   A direct TLS 1.3 connection with X25519MLKEM768 and the returned SNI
   reached the sandbox. A request with the wrong SNI did not.

An independent API database test lost the operation after opt-out on
f82421c92 and preserved it on 781aebbb2. The Kind harness supplied that
operation separately and used local client certificates in place of the
workspace manager's OIDC login. The test did not run the full UI-to-hub
workflow or measure uninterrupted restart duration.

### Private listener certificate replacement

At 00:50:08 UTC I replaced the application TLS Secret in the disposable
workspace. By 00:50:24 the certificate in the supervisor pod's mounted
volume had the new SHA-256 fingerprint. At 00:52:19 a fresh TLS handshake
still returned the old fingerprint. A normal OpenShell sandbox stop and
start loaded the new certificate. The image IDs and service URL stayed
the same. After restarting the test application from its persistent
workspace, a verified request to the service hostname returned HTTP/2
status 200 with TLS 1.3 and X25519MLKEM768. The backend used HTTP/1.1.

Treat rotation as a release blocker. Watching only the Secret misses the
certificate that the process serves. Until live reload is qualified, renew
early and keep overlapping valid trust. Identify supervisors still using
old material and obtain explicit confirmation for a same-image restart.
Verify the served certificate before retiring old trust. A compromised,
expired or untrusted certificate must stop traffic immediately. Do not
silently restart a sandbox or bypass verification to restore service.
The test used temporary certificates, local TCP forwarding and a local
gateway. The test cluster and client keys were removed.

### Repeat the certificate check

Run `scripts/test-verify-supervisor-certificate.sh` with OpenSSL 3.5 or later
to test the probe on loopback. For each supervisor use an approved isolated
test path to its listener, with no TLS termination along that path. Do not
open the production NetworkPolicy to a test client. Supply only the public
gateway CA bundle and expected public listener certificate. The final
argument is the required remaining lifetime in seconds.

```sh
scripts/verify-supervisor-certificate.sh 127.0.0.1:39435 \
  nowkiw3vd4olsn6e.apps.invalid gateway-ca.pem renewed-leaf.pem 86400
```

Check the expected leaf against the old process after renewal and confirm
that a stale process fails. After an explicitly approved restart, confirm
the replacement leaf passes, then repeat the service request through the
public gateway. Check every replica before removing overlapping trust.
The probe checks one TLS connection. It does not test application readiness,
change any resource, or implement automatic rotation.

## Native hub and spoke on IBM 107, 16 December UTC

This run used a second, independent installation on OpenShift 4.22.20.
The hub and the remote-controller registration shared one physical cluster.
Each had a managed gateway, workspace, supervisor and persistent sandbox.
Separate application and OpenShell Gateway API resources served two test
domains each. The existing hyp0 controllers and listeners were outside this test.
The database and Keycloak were ephemeral. A synthetic identity provider
exercised the hub broker and directory mapping. Public DNS worked, but Route 53
refused DNS-01 writes for the nested test domains. Chromium trusted a test CA
in an isolated profile. No browser certificate errors were bypassed.

| Test | Observation |
| --- | --- |
| OpenShell CLI over the external gateway | Created a sandbox, ran a loopback server and received a hashed URL from service expose. |
| Lazy provisioning | A new gateway with zero services had no service proxy. First exposure created the proxy and confidential client. |
| OpenShift admission | The supervisor pod address needed create on endpointslices/restricted. After applying the GitOps role and removing the temporary namespace grant, a new route worked. Server dry runs denied a second controller and a port other than 9443. |
| OIDC | Empty realm defaults reproduced invalid_scope on both gateways. The rebuilt controller attached basic, profile and email to an existing client. Chromium completed a fresh broker login and received HTTP 200. |
| UI and CLI | The owner saw two services in the gateway list and in Services after Connection. hsctl listed the same services. |
| Application data | Authenticated HTTP received user ID, name and email without session credentials. A second service echoed an authenticated browser WebSocket message. Public HTTP discarded test identity headers, cookies and authorization. |
| Withdrawal | Disabling the spoke gateway closed a live socket 1.74 seconds after the CLI returned. Twelve requests to the hub service still redirected. The spoke routes and proxy disappeared. The sandbox and supervisor pod identities remained unchanged. |
| Recovery | A server-side apply conflicted with the prior grant revocation. The repaired controller restored the grant using a conditional merge. The mounted grant took about 37 seconds to reach discovery. Both services returned without manual cleanup. A second cycle began with public HTTP 200 and restored sign-in on both services. |

The custom controller image replaced the binary in the earlier test image.
Repeat on release digests with real SSO and public wildcard issuance. Check
availability during restart. While the controller or routes converged, probes
received HTTP 500 or 404 before redirects resumed. These denials did not
expose application data. They are an availability gap. This run does not
establish certificate rotation, PQ protection of every hop, a cross-cluster
network path, or safe migration of existing hyp0 traffic.

## Native follow-up on IBM 107, 16 December UTC

### Supervisor restart

A running managed sandbox kept its old listener certificate after renewal.
The Services confirmation started a restart. The supervisor pod UID changed,
both image digests stayed identical, and the served certificate matched the
renewed leaf. A marker in /sandbox survived and a marker in /tmp disappeared.
The service URL stayed the same. After the test server was started again,
Chromium signed in and received HTTP 200. A sandbox whose command had already
completed was refused by the restart guard. This test did not upgrade a
gateway or a supervisor.

### Application Gateway client credentials

The Kubernetes SDS reference for the authorization client stayed warming on
the installed Gateway. Protected requests returned 403. Giving the proxy
permission to get the named Secret did not fix it. That test grant was
removed. A separate-file projection then produced missing-file errors and
both Envoy processes aborted when the spoke was added. Do not deploy that
intermediate configuration.

The tested replacement uses Gateway infrastructure parameters and a projected
directory. Each controller publishes its own certificate and key together in
one SDS document. Envoy watches the directory. The readiness probe checks
active names with the admin response masked to name only. The Gateway service
account cannot list Secrets. An empty initial response is rejected until the
Secret projects. Do not treat an empty response as revocation of a previously
loaded credential. Withdraw routes and filters on teardown.

Starting the two replicas without either credential and then starting the
controllers produced both active names on both replicas. Renewing the hub
client certificate from revision 2 to 3 changed the loaded leaf serial on
both replicas within 103 seconds. Neither container restarted. Browser
sign-in returned HTTP 200 for both instances with user, email and name.
Neither test app received session credentials or forged identity.

### Discovery and availability

OpenShell ends WatchServiceRoutes after one minute. Starting a replacement
at 45 seconds avoids the planned disconnect. A test covers a concurrent
withdrawal, cancellation and loss of the active stream during renewal.

On the controller build from 0f07ec934, 165 rounds sampled both app hosts
on both public addresses with HTTP/2 and X25519MLKEM768. The hub returned
330 redirects. The spoke returned 12 HTTP 500 and 10 HTTP 404 responses
during startup, then 308 redirects. The final 616 requests all returned 302,
including during certificate renewal. This sampled unauthenticated requests.
It does not establish uninterrupted authenticated streams or zero downtime.

### Admission and recovery

The temporary cluster-wide endpoint grant and test probe binding were removed.
The isolated controllers used their own namespaced grants. Server dry runs
allowed each controller's own endpoint and probe bindings and denied the four
cross-instance combinations. The test also retained a separate namespace
allowlist for the two test accounts. The ownership policy itself returned
denials for both grant types. Deleting all four bindings with their respective
controllers stopped and starting each controller with fresh caches recreated
the bindings. Confirm that no other role grants cluster-wide EndpointSlice
creation before relying on the parent permission check.

## Follow-up on IBM 107, 16 December 2026

The later run used [Konflux PR images](https://github.com/openshift-online/hypershell/issues/1435#issuecomment-7775252391)
and publicly trusted wildcard certificates. [Real RH SSO](https://github.com/openshift-online/hypershell/issues/1435#issuecomment-7776130226)
returned to the original application with HTTP 200 after certificate renewal.
The temporary client, registration job and DNS permissions were removed.
The hub and spoke shared one cluster. Remote spoke routing and promoted images
still need verification before release.

During a restart of the single spoke controller, 130 anonymous HTTPS samples
gave 70 redirects, five 403s, eight 404s and 47 HTTP 500s. About 75 seconds
elapsed between successful redirects across the gap. All 130 hub samples
redirected. Include the interruption in the maintenance notice.

In a separate test, 200 sequential fresh hybrid TLS connections to the spoke
(300 ms pause between requests) all returned a 302. Pod metrics before the
test showed 30 and 38 millicores, 85 and 86 MiB for the two Envoys and 1
millicore, 13 MiB for OAuth2 Proxy. During the test the highest observed
values were 42 millicores and 86 MiB per Envoy and 2 millicores and 13 MiB
for OAuth2 Proxy. This measures sign-in redirects only. Both Envoy pods
reported the documented requests and limits after the infrastructure
ConfigMap change. No operator-managed Deployment was edited.
