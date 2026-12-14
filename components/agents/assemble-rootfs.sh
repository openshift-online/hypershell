#!/usr/bin/env bash
set -euo pipefail
variant=$1
arch=$2
# Download separately so vendor tools and RPMs never enter a runtime layer as archives.
python3 /inputs/install-tools.py rpms "/inputs/locks/${variant}-${arch}.json" /rpms
# No enabled repository: the complete dependency closure comes from the lock.
# Keep RPM signature verification as well as SHA-256 verification.
dnf --installroot=/rootfs --releasever=20251124 --disablerepo='*' \
    --setopt=install_weak_deps=False --setopt=localpkg_gpgcheck=True \
    --setopt=keepcache=False -y install --allowerasing /rpms/*.rpm
rm -rf /rootfs/var/cache/* /rootfs/var/log/* /rpms
# The base image's pip ships CycloneDX documents the roxctl-scan task cannot
# index (CICD-ECC-08); RPM-owned files are kept.
bash /inputs/strip-python-cyclonedx.sh /rootfs/usr /rootfs
# No system package manager in either final image. RPM inventory remains for scanners.
install -d -m 0755 /rootfs/usr/local/bin /rootfs/usr/share/hypershell/agent-runtime
cp /inputs/locks/*.json /rootfs/usr/share/hypershell/agent-runtime/
# The OpenShell sandbox runs this image with runAsUser=runAsGroup=<arbitrary uid>
# (supplementalGroupsPolicy: Strict), so the pod belongs to neither the image
# owner (10001) nor group 0. Group-0 writable dirs therefore never apply. Make
# HOME and the workspace world-writable with the sticky bit (the /tmp pattern) so
# seed-workspace and the agent can write regardless of the injected uid/gid.
install -d -m 1777 /rootfs/home/agent /rootfs/sandbox
chown 10001:0 /rootfs/home/agent /rootfs/sandbox
printf "agent:x:10001:0:HyperShell agent:/home/agent:/bin/bash\n" >> /rootfs/etc/passwd
if [ "${variant}" = full ]; then
    # Fullsend sandbox contract (agent-runtime-images.spec.md, ARI-08), mirroring
    # Containerfile.fullsend-sandbox. The Fullsend base policy
    # (.fullsend/policies/base.yaml) runs the agent as user and group `sandbox`,
    # which the OpenShell supervisor resolves by name in /etc/passwd and
    # /etc/group, and OpenShell sets HOME from that entry (/sandbox). The
    # `supervisor` account matches the OpenShell sandbox user model. The
    # HyperShell platform keeps running as `agent` (10001) with HOME=/home/agent;
    # /sandbox stays mode 1777 so arbitrary platform uids can still write to it.
    printf "supervisor:x:10002:10002:OpenShell supervisor:/:/sbin/nologin\n" >> /rootfs/etc/passwd
    printf "sandbox:x:10003:10003:Fullsend sandbox:/sandbox:/bin/bash\n" >> /rootfs/etc/passwd
    printf "supervisor:x:10002:\nsandbox:x:10003:\n" >> /rootfs/etc/group
    install -d -o 10003 -g 10003 -m 0755 /rootfs/sandbox/.claude /rootfs/sandbox/.config \
        /rootfs/sandbox/.cache /rootfs/sandbox/.cache/go-build \
        /rootfs/sandbox/go /rootfs/sandbox/go/pkg /rootfs/sandbox/go/pkg/mod
    # Pre-seed Claude Code trust state so non-interactive `claude -p` never stops
    # at the onboarding or workspace-trust prompt.
    cat > /rootfs/sandbox/.claude.json <<'EOF'
{
  "hasCompletedOnboarding": true,
  "bypassPermissionsModeAccepted": true,
  "theme": "dark",
  "projects": {
    "/sandbox": { "hasTrustDialogAccepted": true, "hasTrustDialogHooksAccepted": true }
  }
}
EOF
    chown 10003:10003 /rootfs/sandbox/.claude.json
    # OpenShell injects its proxy CA at /etc/openshell-tls/ca-bundle.pem at run
    # time; point the path at the system bundle until then (NVIDIA/OpenShell#886).
    install -d -m 0755 /rootfs/etc/openshell-tls
    # Hummingbird has no /etc/pki/tls/certs/ca-bundle.crt; use the extracted bundle.
    ln -sf /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem /rootfs/etc/openshell-tls/ca-bundle.pem
fi
# Remove setuid/setgid modes inherited from OS packages.
find /rootfs -xdev -type f -perm /6000 -exec chmod a-s {} +
