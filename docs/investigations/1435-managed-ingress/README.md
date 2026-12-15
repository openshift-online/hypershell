# Managed sandbox service verification, 15 December 2026

[Verification branch](https://github.com/openshift-online/hypershell/tree/76028bd18) based on [Fullsend #1449](https://github.com/openshift-online/hypershell/pull/1449) at b1fb23bf8. This test extends the earlier TLS-only experiment.

## What ran

- A disposable Linux Kind cluster with the Red Hat proxy 1.36.10 and Istiod 1.28.10 builds. The application Gateway used an external IP on the Kind node. It reported Accepted and Programmed. The Gateway listener selected managed namespaces. The initial test used Kind networking. A second run installed the Kubernetes SIG Network policy controller and verified denial from the neighboring namespace.
- OpenShell CLI, gateway and supervisor v0.1.11-rhaiv.1, Agent Sandbox v0.5.6 and cert-manager v1.21.1. The gateway ran in managed workspace mode, used hashed names and disabled gateway service forwarding. The lab enabled local CLI mTLS authentication separately from discovery. Production CLI login through RH SSO was outside the test.
- The controller's Helm exposure values, reader certificate, default workspace setup, service discovery watch, proxy provisioning, client provisioning, exact callback registration, policy and route reconciliation, active proxy checks and authorization handler. Test harnesses called these functions. A separate in-cluster authorization harness used live discovery, treated discovered routes as served after the external reconciliation check and used the service DNS name to connect to OAuth2 Proxy. This was not a full fleet reconciliation or API authorization test.
- OAuth2 Proxy v7.15.6, a disposable Keycloak 26.7.2 realm and a synthetic user. The Java 21 server used an in-pod TLS 1.3 hybrid frontend to a loopback HTTP port. Browser tests used Chromium with DNS overrides and test certificate pins.

## Procedure and observed results

1. Create a managed gateway and the demo sandbox with an HTTP echo service on port 8000. Run `openshell service expose demo 8000 web`. The CLI returned `https://j2wyluhfvfb22yxy.apps.invalid/`. The reader found the same host on the discovery stream. The controller registered its exact callback and started the per-gateway proxy.
2. Verify the route uses the proxy on port 4443 for OAuth paths. The other backend was the service-specific selectorless Service on port 9443. Its only EndpointSlice address matched the supervisor pod IP and differed from the workload IP. No application request passed through the OpenShell gateway.
3. In a new browser session request /allowed. The service and /oauth2/start returned 302. Keycloak returned 200. Login and /oauth2/callback returned 302. The browser returned to /allowed with 200. The cookie used the __Host- prefix, the exact host, path /, Secure and HttpOnly.
4. The application saw the synthetic profile and user ID even with forged identity headers in the client request. It received neither Authorization nor Cookie. A same-host WebSocket exchanged a message.
5. Run `openshell service delete demo web`. Two seconds later the unauthenticated request returned 404 while HTTPRoute still existed. Reconciliation then removed the route, policies, Service, EndpointSlice and the gateway's upstream filter while preserving the neighboring filter. Repeat exposure. The first eight-second discovery check timed out. A retry confirmed the same URL and the browser and WebSocket checks passed again.

[Sign-in](real-signin.png) · [Authenticated application](real-backend.png)

## Network isolation follow-up

The [policy controller](https://github.com/kubernetes-sigs/kube-network-policies/tree/f2b341915cb8a0f1fc40be9368c0afe19eaf62c2) ran on the same disposable Kind node. A sibling gateway pod could reach its own gateway on 8080. Direct TCP connections to the test supervisor on 9443, the OAuth2 Proxy pod on 4443 and the authorization service on 19001 failed. Packet verdicts showed denied traffic. With the baseline controller grant to supervisor listeners removed, Chromium still completed login, credential checks and the authenticated WebSocket test.

## Remaining qualification

Test a continuously running production controller with actual API and UI state, the target CNI on each cluster, RH SSO, public opt-out, isolation across gateways, rejection and replacement of enforcement resources, rotation, lease expiry, controlled cutover and rollback. Confirm each physical cluster independently. No production traffic was moved.
