# Application Gateway verifier release

**ID prefix:** CICD-VRF

## Purpose

Release the application Gateway verifier from the existing controller image,
retaining the promoted verifier across unrelated controller changes to avoid
interrupting sandbox services.

## Requirements

### Requirement: CICD-VRF-01 -- Immutable verifier inputs

A managed release containing the verifier SHALL record `appsVerifier.protocol`
as `v1` and `appsVerifier.fingerprint` as a SHA-256 digest in its OCI bundle.
The fingerprint SHALL cover the accepted controller component's native verifier
package and transitive build inputs for Linux amd64 and arm64, protocol,
dispatch, build settings, pinned compiler and runtime images. Controller-only
sources outside that graph and chart version changes SHALL leave it stable.
An optional change to `components/control-plane/internal/appsverifier/SECURITY_REBUILD`
SHALL force a different fingerprint. Absence contributes an empty epoch.

#### Scenario: CICD-VRF-01.01 -- Changes to verifier inputs

- GIVEN an accepted Snapshot with controller and manifest revisions that differ
- WHEN a release is published
- THEN the fingerprint SHALL use the controller source revision and released image digest
- AND changing a transitive TLS package, either native graph, build recipe or security epoch SHALL change the fingerprint.

#### Scenario: CICD-VRF-01.02 -- Incomplete evidence

- GIVEN a controller revision containing the verifier
- WHEN an architecture is missing or its evidence fails integrity verification
- THEN publication SHALL fail before pushing the bundle.

### Requirement: CICD-VRF-02 -- Independent promotion

GitOps SHALL select a verifier digest through the existing release-bundle PR.
The first compatible bundle, a changed fingerprint or a new digest rebuilt
from the same source SHALL select that bundle's controller image. A retained
pin SHALL be validated against its original immutable bundle. Invalid
provenance, missing metadata after activation or an unsupported protocol SHALL
block promotion. Rolling versions SHALL interoperate over v1. An incompatible
upgrade requires a staged compatibility change. Rollback SHALL use a new
validated release of compatible known-good inputs.

#### Scenario: CICD-VRF-02.01 -- Unrelated controller release

- GIVEN a previously promoted verifier and an unrelated controller source change
- WHEN the new bundle has the same verifier fingerprint
- THEN the workload controller SHALL advance while the verifier keeps its promoted digest
- AND the shared Gateway Pod template SHALL remain unchanged.

#### Scenario: CICD-VRF-02.02 -- Security rebuild

- GIVEN a promoted verifier
- WHEN the accepted controller source revision is rebuilt at a new digest
- THEN the same release PR SHALL advance the verifier to that digest.
