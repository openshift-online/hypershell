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
