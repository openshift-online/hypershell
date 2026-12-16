# Repository map

## Structure

- `components/api-server/` - Go REST + gRPC API microservice (rh-trex-ai framework), PostgreSQL-backed
- `components/control-plane/` - Go service, watches API server via gRPC and reconciles gateway resources into K8s
- `packages/gateway-management-ui/` - Private reusable React package containing canonical gateway management workflows
- `packages/operational-dashboard-ui/` - Private reusable React package containing the operational metrics dashboard
- `packages/spec-viewer-ui/` - Spec viewer: search and read `specs/` with test traceability; local via `make spec-ui`, deployed inside the fleet dashboard at `/specs/`
- `specs/` - Desired state of the system; find the file that owns a spec ID
  (`MODULE-GROUP-NN`) in the registry `specs/ids.md`, or search with `make spec-ui`.
  Folders: ([platform](../../specs/platform/), [standards](../../specs/standards/))
- `skills/` - Agent skills; see [workflow.md](workflow.md) for when to use each
- `apm.yml` - APM manifest declaring upstream skill dependencies

## Key files

- API server entry point: `components/api-server/cmd/hypershell/main.go`
- Control plane reconciler: `components/control-plane/internal/reconciler/reconciler.go`
- Control plane watcher: `components/control-plane/internal/watcher/watcher.go`
- OpenAPI specs: `components/api-server/openapi/`
- Protobuf definitions: `components/api-server/proto/`

## Domain model

| Kind | Purpose |
|------|---------|
| **Gateway** | API gateway instance deployed on a cluster |
| **ManagedCluster** | Kubernetes cluster registered into the platform |

All resources are top-level; tenancy is enforced by RBAC (platform-level and
per-gateway), not by a resource grouping.
Gateway databases are not API resources: the control plane provisions one
PostgreSQL database and role per gateway on the server named by the mounted
`hypershell-gateway-database-admin` Secret (`specs/platform/openshell-gateway-database.spec.md`).

## Resource flow

```
Clusters Registered -> Gateway Deployed on Cluster -> Traffic Flows
```
