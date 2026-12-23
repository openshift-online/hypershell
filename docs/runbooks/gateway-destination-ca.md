# Runbook: rotate a gateway's destination CA

A gateway's additional destination CA bundle lets its sandbox supervisors trust
private-PKI HTTPS destinations. It does not configure gateway ingress, OIDC,
Vault or database trust, and it does not grant network access. The caller must
have permission to update the gateway. Supply public PEM certificates only, with
no private keys, and keep the bundle at or below 256 KiB.

## Rotate

1. Coordinate a stop/start window with sandbox owners. Stop/start interrupts
   running sandbox processes; durable workspace data is retained.
2. Prepare a PEM file containing both the current and replacement CA
   certificates while destinations transition. Verify that it contains the
   intended public certificates and no keys.
3. Set the bundle with `hsctl update gateway GATEWAY_ID
   --additional-ca-bundle-file bundle.pem`. The gateway controller creates a
   new content-addressed ConfigMap and rolls the gateway workload. Check the
   gateway's status and wait for it to be ready before restarting sandboxes.
4. Stop and start each affected sandbox so its supervisor picks up the new
   trust generation. Verify access to the private-PKI destination from a
   sandbox and investigate gateway or supervisor errors if access fails.
5. After destinations no longer use the old CA, repeat the update and the
   sandbox stop/start with a bundle containing only the replacement CA.

To remove user-supplied trust, run `hsctl update gateway GATEWAY_ID
--additional-ca-bundle ''`, wait for reconciliation, then stop and start the
sandboxes. Any configured operator bundle applies again after user trust is
cleared. By default the user and operator bundles are combined; an operator may
set `GATEWAY_ADDITIONAL_CA_MERGE_MODE=user-only` to use only the user bundle.
Include all required user roots during rotation and coordinate with the
operator if unsure which policy applies.

If the rollout or connectivity fails, restore the previous PEM bundle with the
same update command and repeat the sandbox stop/start. The API rejects invalid
bundles. A configured but unavailable operator source can also prevent
reconciliation; inspect the control-plane logs and source ConfigMap.

Operator bundle rotation follows the separate procedure in
[OSG-TLS-07](../../specs/platform/openshell-gateway-tls.spec.md): source
ConfigMaps are not watched directly and a controller restart is needed to
recheck existing gateways.
