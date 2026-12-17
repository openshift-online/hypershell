import {
  Alert,
  Button,
  Content,
  ExpandableSection,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  Spinner,
  Stack,
  StackItem,
  Tooltip,
} from "@patternfly/react-core";
import { CopyIcon } from "@patternfly/react-icons";
import { useQuery } from "@tanstack/react-query";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import type { GatewayAccessGrantRecord } from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { CommandBlock } from "../gateways/editable-command";
import commandStyles from "../gateways/gateway-connection-steps.module.css";
import { messages } from "../messages";
import { buildWorkspaceMembershipCommand } from "../service-accounts/service-account-commands";
import { accessDirectoryQueryKey } from "./access-data";
import { grantDisplayName } from "./access-role";

// The default OpenShell workspace new users are added to (GAM). The admin can
// change WORKSPACE_NAME in the copied command before running it.
const defaultWorkspace = "default";

// WorkspaceAccessCommand renders the gateway-admin instructions plus the copyable
// `openshell workspace member add` command for a resolved subject. subject is
// undefined while a lookup is pending/failed; the caller passes isPending so this
// can show a spinner rather than the "unavailable" error during the lookup.
// result is the grant result text; it can change while the dialog is open as
// the default-workspace membership state changes, so it is a polite live
// region (WEB-ACC-05).
export function WorkspaceAccessCommand({
  availableWorkspaces,
  isCommandAdvanced = true,
  isPending = false,
  result,
  serviceAccountName,
  subject,
}: {
  availableWorkspaces?: readonly string[];
  isCommandAdvanced?: boolean;
  isPending?: boolean;
  result?: string;
  /** Set for a platform service account: the unavailable command alert says
   * "account" (WEB-ACC-02). */
  serviceAccountName?: string;
  subject: string | undefined;
}) {
  const intl = useIntl();
  const command = subject
    ? buildWorkspaceMembershipCommand(subject, defaultWorkspace)
    : undefined;
  const isServiceAccount = serviceAccountName !== undefined;

  if (isPending) {
    return (
      <Spinner
        aria-label={intl.formatMessage(messages.accessWorkspaceLookupPending)}
        size="md"
      />
    );
  }
  if (!command) {
    // The grant result stays visible when no command can be built, for
    // example for an account found by client ID, whose subject the caller
    // cannot read.
    const unavailable = (
      <Alert
        isInline
        title={intl.formatMessage(
          isServiceAccount
            ? messages.accessAccountSubjectUnavailable
            : messages.accessWorkspaceSubjectUnavailable,
        )}
        variant={isServiceAccount ? "info" : "warning"}
      />
    );
    return result === undefined ? (
      unavailable
    ) : (
      <Stack hasGutter>
        <StackItem>
          <Content aria-live="polite" component="p">
            {result}
          </Content>
        </StackItem>
        <StackItem>{unavailable}</StackItem>
      </Stack>
    );
  }
  // The shared command block reports copy success and failure (WEB-GLIS-29).
  const commandBlock = (
    <div className={commandStyles.steps}>
      <CommandBlock
        copyAriaLabel={intl.formatMessage(messages.copyWorkspaceGrantCommand)}
        copyText={command}
      />
    </div>
  );
  return (
    <Stack hasGutter>
      <StackItem>
        {result === undefined ? (
          <Content component="p">
            {intl.formatMessage(messages.accessWorkspaceGrantIntro)}
          </Content>
        ) : (
          <Content aria-live="polite" component="p">
            {result}
          </Content>
        )}
      </StackItem>
      {availableWorkspaces?.length ? (
        <StackItem>
          <Content component="p">
            {intl.formatMessage(messages.accessAvailableWorkspaces, {
              workspaces: [...availableWorkspaces]
                .sort((workspace, nextWorkspace) =>
                  workspace.localeCompare(nextWorkspace),
                )
                .join(", "),
            })}
          </Content>
        </StackItem>
      ) : null}
      <StackItem>
        {isCommandAdvanced ? (
          <ExpandableSection
            toggleText={intl.formatMessage(messages.advancedWorkspaceCommand)}
          >
            {commandBlock}
          </ExpandableSection>
        ) : (
          commandBlock
        )}
      </StackItem>
    </Stack>
  );
}

// resolveSubject looks a username up in the gateway directory and returns the
// matching user's subject. The grant row carries no subject (it is a Keycloak
// projection, not stored), so it is looked up on demand (GAM).
function useSubjectLookup(
  gatewayId: string,
  username: string,
  enabled: boolean,
) {
  const { gateways } = useGatewayUi();
  return useQuery({
    enabled,
    queryFn: async ({ signal }) => {
      const candidates = await gateways.searchGatewayDirectory(
        gatewayId,
        username,
        signal,
      );
      const match = candidates.find(
        (candidate) =>
          candidate.username.toLowerCase() === username.toLowerCase(),
      );
      return match?.subject ?? "";
    },
    queryKey: [...accessDirectoryQueryKey(gatewayId, username), "subject"],
    staleTime: 60_000,
  });
}

// usePlatformServiceAccountSubject reads an account row's subject from the
// account record, which only a caller who may read the account can do
// (PLAT-PSA-06). One request when the command opens, never one per row.
function usePlatformServiceAccountSubject(
  gatewayId: string,
  serviceAccountId: string,
  enabled: boolean,
) {
  const { gateways } = useGatewayUi();
  return useQuery({
    enabled,
    queryFn: ({ signal }) =>
      gateways.getPlatformServiceAccountSubject(serviceAccountId, signal),
    queryKey: [
      "gateways",
      "detail",
      gatewayId,
      "access",
      "service-account-subject",
      serviceAccountId,
    ],
    retry: false,
    staleTime: 60_000,
  });
}

// GrantWorkspaceAccessAction is the per-row icon that re-opens the "Grant
// workspace access" command for an existing user, looking the subject up on open.
export function GrantWorkspaceAccessAction({
  availableWorkspaces,
  gatewayId,
  grant,
}: {
  availableWorkspaces: readonly string[];
  gatewayId: string;
  grant: GatewayAccessGrantRecord;
}) {
  const intl = useIntl();
  const titleId = useId();
  const [isOpen, setIsOpen] = useState(false);
  // The realm directory holds no platform service accounts, so an account
  // row reads its subject from the account record when the caller may read
  // it (PLAT-PSA-06, PLAT-PSA-09).
  const isServiceAccount = grant.serviceAccountId !== undefined;
  const canReadAccount =
    isServiceAccount && grant.canViewServiceAccount === true;
  const personLookup = useSubjectLookup(
    gatewayId,
    grant.username,
    isOpen && !isServiceAccount,
  );
  const accountLookup = usePlatformServiceAccountSubject(
    gatewayId,
    grant.serviceAccountId ?? "",
    isOpen && canReadAccount,
  );
  const lookup = isServiceAccount ? accountLookup : personLookup;
  const label = intl.formatMessage(messages.copyWorkspaceGrantCommand);

  return (
    <>
      <Tooltip content={label}>
        <Button
          aria-label={label}
          icon={<CopyIcon />}
          onClick={() => {
            setIsOpen(true);
          }}
          variant="plain"
        />
      </Tooltip>
      {isOpen ? (
        <Modal
          aria-labelledby={titleId}
          isOpen
          onClose={() => {
            setIsOpen(false);
          }}
          variant={ModalVariant.medium}
        >
          <ModalHeader
            labelId={titleId}
            title={intl.formatMessage(messages.grantWorkspaceAccess)}
          />
          <ModalBody>
            <WorkspaceAccessCommand
              availableWorkspaces={availableWorkspaces}
              isCommandAdvanced={false}
              isPending={
                (!isServiceAccount || canReadAccount) && lookup.isPending
              }
              serviceAccountName={
                isServiceAccount ? grantDisplayName(grant) : undefined
              }
              subject={
                !isServiceAccount || canReadAccount ? lookup.data : undefined
              }
            />
          </ModalBody>
          <ModalFooter>
            <Button
              onClick={() => {
                setIsOpen(false);
              }}
              variant="primary"
            >
              {intl.formatMessage(messages.close)}
            </Button>
          </ModalFooter>
        </Modal>
      ) : null}
    </>
  );
}
