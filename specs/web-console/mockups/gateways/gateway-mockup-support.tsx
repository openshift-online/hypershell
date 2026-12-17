/**
 * Mockup-local stand-ins for gateway UI pieces. Mockups are self-contained:
 * they never import production code, so these are simple PatternFly versions
 * that look like the production pieces without depending on them.
 */
import { useState } from "react";
import {
  Button,
  ClipboardCopyButton,
  CodeBlock,
  CodeBlockAction,
  CodeBlockCode,
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
  MenuToggleCheckbox,
  Modal,
  ModalBody,
  ModalHeader,
  ProgressStep,
  ProgressStepper,
  Stack,
  StackItem,
} from "@patternfly/react-core";
import { SyncAltIcon } from "@patternfly/react-icons";

export interface GatewayConnection {
  activeSandboxCount?: number;
  canDelete?: boolean;
  canEdit?: boolean;
  clusterId: string;
  clusterName: string;
  clusterType?: "AWS VPN" | "IBM Public" | "IBM Public Kata";
  consoleUrl?: string;
  createdAt?: string;
  createdBy?: string;
  endpoint?: string;
  gatewayVersion?: string;
  id: string;
  name: string;
  oidcAudience?: string;
  oidcClientId?: string;
  oidcIssuer?: string;
  phase?: string;
  status: string;
}

export type ProvisioningConditionStatus =
  "Complete" | "Failed" | "InProgress" | "Pending";

export interface ProvisioningCondition {
  conditionStatus: ProvisioningConditionStatus;
  message: string;
  type: string;
}

export const sandboxConnectDocsUrl =
  "https://docs.nvidia.com/openshell/how-it-works/sandboxes/overview#connect-to-a-sandbox";
const installScriptUrl =
  "https://raw.githubusercontent.com/openshift-online/hypershell/main/scripts/install-openshell.sh";

const safeShellArgument = /^[A-Za-z0-9_./:@%+=,-]+$/;

export function shellArgument(value: string) {
  if (safeShellArgument.test(value)) {
    return value;
  }
  return `'${value.replaceAll("'", `'"'"'`)}'`;
}

function isReadyToConnect(gateway: GatewayConnection) {
  return (
    gateway.phase?.trim().toLocaleLowerCase() === "running" &&
    Boolean(gateway.endpoint)
  );
}

export function buildGatewayAddCommand(
  gateway: GatewayConnection,
): string | undefined {
  if (!isReadyToConnect(gateway) || !gateway.endpoint) {
    return undefined;
  }
  const parts = [
    "openshell gateway add",
    `--name ${shellArgument(gateway.name)}`,
  ];
  if (gateway.oidcIssuer && gateway.oidcClientId && gateway.oidcAudience) {
    parts.push(
      `--oidc-issuer ${shellArgument(gateway.oidcIssuer)}`,
      `--oidc-client-id ${shellArgument(gateway.oidcClientId)}`,
      `--oidc-audience ${shellArgument(gateway.oidcAudience)}`,
    );
  }
  parts.push(shellArgument(gateway.endpoint));
  return parts.join(" \\\n  ");
}

export function buildOpenShellInstallCommand(
  gateway: GatewayConnection,
): string | undefined {
  const version = gateway.gatewayVersion?.trim();
  if (!isReadyToConnect(gateway) || !version) {
    return undefined;
  }
  const installerVersion = version.startsWith("v") ? version : `v${version}`;
  return [
    "curl -LsSf \\",
    `  ${installScriptUrl} \\`,
    `  | OPENSHELL_VERSION=${shellArgument(installerVersion)} sh`,
    'export PATH="$HOME/.local/bin:$PATH"',
  ].join("\n");
}

export function CommandBlock({
  copyAriaLabel,
  copyText,
}: {
  copyAriaLabel: string;
  copyText: string;
}) {
  const [copied, setCopied] = useState(false);
  return (
    <CodeBlock
      actions={
        <CodeBlockAction>
          <ClipboardCopyButton
            aria-label={copyAriaLabel}
            exitDelay={copied ? 1500 : 600}
            id={`copy-${copyAriaLabel.replace(/\W+/g, "-")}`}
            onClick={() => setCopied(true)}
            textId={`code-${copyAriaLabel.replace(/\W+/g, "-")}`}
            variant="plain"
          >
            {copied ? "Copied" : "Copy to clipboard"}
          </ClipboardCopyButton>
        </CodeBlockAction>
      }
    >
      <CodeBlockCode>{copyText}</CodeBlockCode>
    </CodeBlock>
  );
}

const stepLabels: Record<string, { active: string; complete: string }> = {
  ConsoleReady: { active: "Starting console", complete: "Console ready" },
  DatabaseReady: {
    active: "Provisioning database",
    complete: "Database ready",
  },
  EnvironmentReady: {
    active: "Preparing environment",
    complete: "Environment ready",
  },
  GatewayDeployed: {
    active: "Deploying gateway",
    complete: "Gateway deployed",
  },
  GatewayHealthy: {
    active: "Verifying gateway health",
    complete: "Health verified",
  },
  IdentityProviderReady: {
    active: "Configuring identity provider",
    complete: "IdP ready",
  },
  Provisioned: { active: "Provisioned", complete: "Provisioned" },
};

const stepVariant: Record<
  ProvisioningConditionStatus,
  "danger" | "default" | "info" | "success"
> = {
  Complete: "success",
  Failed: "danger",
  InProgress: "info",
  Pending: "default",
};

export function GatewayProvisioningStepper({
  conditions,
  consoleReady = false,
}: {
  conditions: readonly ProvisioningCondition[];
  consoleReady?: boolean;
  phase?: string;
}) {
  const serverDone =
    conditions.length > 0 &&
    conditions.every((c) => c.conditionStatus === "Complete");
  const steps: ProvisioningCondition[] = [
    ...conditions,
    {
      conditionStatus: consoleReady
        ? "Complete"
        : serverDone
          ? "InProgress"
          : "Pending",
      message: "",
      type: "ConsoleReady",
    },
    {
      conditionStatus: serverDone && consoleReady ? "Complete" : "Pending",
      message: "",
      type: "Provisioned",
    },
  ];
  return (
    <ProgressStepper aria-label="Provisioning progress">
      {steps.map((step) => {
        const label = stepLabels[step.type];
        const title = label
          ? step.conditionStatus === "Complete"
            ? label.complete
            : label.active
          : step.type;
        return (
          <ProgressStep
            description={
              step.conditionStatus === "Failed" && step.message
                ? step.message
                : undefined
            }
            id={step.type}
            isCurrent={step.conditionStatus === "InProgress"}
            key={step.type}
            titleId={`${step.type}-title`}
            variant={stepVariant[step.conditionStatus]}
          >
            {title}
          </ProgressStep>
        );
      })}
    </ProgressStepper>
  );
}

export function ResourceRefreshButton({
  ariaLabel,
  onRefresh,
}: {
  ariaLabel: string;
  onRefresh: () => unknown;
}) {
  return (
    <Button
      aria-label={ariaLabel}
      icon={<SyncAltIcon />}
      onClick={() => {
        onRefresh();
      }}
      title={ariaLabel}
      variant="plain"
    />
  );
}

export function GatewayBulkSelectControl({
  eligibleCount,
  onSelectNone,
  onSelectPage,
  selectedCount,
}: {
  eligibleCount: number;
  onSelectNone: () => void;
  onSelectPage: () => void;
  selectedCount: number;
}) {
  const [isOpen, setIsOpen] = useState(false);
  const allSelected = eligibleCount > 0 && selectedCount === eligibleCount;
  const checked = allSelected ? true : selectedCount > 0 ? null : false;
  return (
    <Dropdown
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={() => setIsOpen(false)}
      toggle={(toggleRef) => (
        <MenuToggle
          aria-label="Bulk select gateways"
          isExpanded={isOpen}
          onClick={() => setIsOpen(!isOpen)}
          ref={toggleRef}
          splitButtonItems={[
            <MenuToggleCheckbox
              aria-label="Select all deletable gateways on this page"
              id="gateway-bulk-select"
              isChecked={checked}
              key="bulk-select"
              onChange={(next) => (next ? onSelectPage() : onSelectNone())}
            >
              {selectedCount > 0 ? `${selectedCount} selected` : undefined}
            </MenuToggleCheckbox>,
          ]}
        />
      )}
    >
      <DropdownList>
        <DropdownItem key="none" onClick={onSelectNone}>
          Select none (0)
        </DropdownItem>
        <DropdownItem key="page" onClick={onSelectPage}>
          Select page ({eligibleCount})
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}

export function GatewayConnectionCommandModal({
  gateway,
  isOpen,
  onClose,
}: {
  gateway: GatewayConnection;
  isOpen: boolean;
  onClose: () => void;
}) {
  const install = buildOpenShellInstallCommand(gateway);
  const add = buildGatewayAddCommand(gateway);
  return (
    <Modal
      aria-labelledby="gateway-connect-title"
      isOpen={isOpen}
      onClose={onClose}
      variant="medium"
    >
      <ModalHeader
        labelId="gateway-connect-title"
        title={`Connect to ${gateway.name}`}
      />
      <ModalBody>
        <Stack hasGutter>
          {install ? (
            <StackItem>
              <CommandBlock
                copyAriaLabel="Copy OpenShell install command"
                copyText={install}
              />
            </StackItem>
          ) : null}
          {add ? (
            <StackItem>
              <CommandBlock
                copyAriaLabel="Copy gateway add command"
                copyText={add}
              />
            </StackItem>
          ) : null}
        </Stack>
      </ModalBody>
    </Modal>
  );
}
