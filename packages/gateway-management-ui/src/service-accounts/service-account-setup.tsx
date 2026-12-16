import {
  Alert,
  Checkbox,
  ClipboardCopy,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  ExpandableSection,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import { defaultWorkspaceServiceAccountResult } from "../access/default-workspace-status";
import type {
  OpenShellGatewayServiceAccountConnection,
  OpenShellGatewayServiceAccountRecord,
} from "../application/gateway-types";
import { CommandBlock } from "../gateways/editable-command";
import commandStyles from "../gateways/gateway-connection-steps.module.css";
import { messages } from "../messages";
import { SecretValueField } from "../shared/secret-value-field";
import {
  buildClientCredentialsScript,
  buildOpenShellServiceAccountScript,
  buildWorkspaceMembershipCommand,
} from "./service-account-commands";

function CopyableValue({ label, value }: { label: string; value?: string }) {
  const intl = useIntl();
  return value ? (
    <ClipboardCopy
      clickTip={intl.formatMessage(messages.copied)}
      copyAriaLabel={`${intl.formatMessage(messages.copy)} ${label}`}
      hoverTip={intl.formatMessage(messages.copy)}
      isCode
      isReadOnly
      textAriaLabel={label}
    >
      {value}
    </ClipboardCopy>
  ) : (
    intl.formatMessage(messages.unknownValue)
  );
}

/**
 * A setup command in the shared command block, which reports copy success and
 * failure (WEB-GLIS-29). When the command cannot be built, the warning alert
 * takes its place and no incomplete command is shown.
 */
function SetupCommand({
  copyLabel,
  script,
}: {
  copyLabel: string;
  script?: string;
}) {
  const intl = useIntl();
  if (!script) {
    return (
      <Alert
        isInline
        title={intl.formatMessage(messages.serviceAccountCommandsUnavailable)}
        variant="warning"
      />
    );
  }
  return (
    <div className={commandStyles.steps}>
      <CommandBlock copyAriaLabel={copyLabel} copyText={script} />
    </div>
  );
}

export function ServiceAccountSetupView({
  account,
  clientSecret,
  connection,
  isAcknowledged,
  onAcknowledgedChange,
  skippedDefaultWorkspace = false,
}: {
  account: OpenShellGatewayServiceAccountRecord;
  clientSecret?: string;
  connection: OpenShellGatewayServiceAccountConnection;
  isAcknowledged: boolean;
  onAcknowledgedChange: (value: boolean) => void;
  skippedDefaultWorkspace?: boolean;
}) {
  const intl = useIntl();
  const [isJwtExpanded, setIsJwtExpanded] = useState(false);
  const [isOpenShellExpanded, setIsOpenShellExpanded] = useState(true);
  const acknowledgementId = useId();
  const openShellScript = buildOpenShellServiceAccountScript(
    account.name,
    connection,
  );
  const jwtScript = buildClientCredentialsScript(connection);
  const workspaceMembershipScript =
    account.role === "openshell-user"
      ? buildWorkspaceMembershipCommand(account.subject)
      : undefined;
  return (
    <Stack hasGutter>
      <StackItem>
        <Alert
          isInline
          title={intl.formatMessage(
            clientSecret
              ? messages.serviceAccountSecretOnce
              : messages.serviceAccountSecretUnavailable,
          )}
          variant={clientSecret ? "warning" : "info"}
        />
      </StackItem>
      <StackItem>
        <DescriptionList isHorizontal>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.clientId)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              <CopyableValue
                label={intl.formatMessage(messages.clientId)}
                value={connection.clientId}
              />
            </DescriptionListDescription>
          </DescriptionListGroup>
          {clientSecret ? (
            <DescriptionListGroup>
              <DescriptionListTerm>
                {intl.formatMessage(messages.clientSecret)}
              </DescriptionListTerm>
              <DescriptionListDescription>
                <SecretValueField secret={clientSecret} />
              </DescriptionListDescription>
            </DescriptionListGroup>
          ) : null}
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.subject)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              <Stack hasGutter>
                <StackItem>
                  <CopyableValue
                    label={intl.formatMessage(messages.subject)}
                    value={account.subject}
                  />
                </StackItem>
                <StackItem>
                  <Content component="p">
                    {intl.formatMessage(messages.subjectHelp)}
                  </Content>
                </StackItem>
              </Stack>
            </DescriptionListDescription>
          </DescriptionListGroup>
        </DescriptionList>
      </StackItem>
      {account.role === "openshell-user" ? (
        <>
          <StackItem>
            <Title headingLevel="h3" size="md">
              {intl.formatMessage(messages.serviceAccountDefaultWorkspaceTitle)}
            </Title>
            <Content component="p">
              {defaultWorkspaceServiceAccountResult(intl.formatMessage, {
                isSkipped: skippedDefaultWorkspace,
                state: account.defaultWorkspace,
              })}
            </Content>
          </StackItem>
          <StackItem>
            <ExpandableSection
              toggleText={intl.formatMessage(messages.advancedWorkspaceCommand)}
              toggleWrapper="h3"
            >
              <Stack hasGutter>
                <StackItem>
                  <Content component="p">
                    {intl.formatMessage(messages.workspaceGrantInstructions)}
                  </Content>
                </StackItem>
                <StackItem>
                  <SetupCommand
                    copyLabel={intl.formatMessage(
                      messages.copyWorkspaceGrantCommand,
                    )}
                    script={workspaceMembershipScript}
                  />
                </StackItem>
              </Stack>
            </ExpandableSection>
          </StackItem>
        </>
      ) : null}
      <StackItem>
        <ExpandableSection
          isExpanded={isOpenShellExpanded}
          onToggle={(_event, expanded) => {
            setIsOpenShellExpanded(expanded);
          }}
          toggleText={intl.formatMessage(messages.openShellCliSetup)}
          toggleWrapper="h3"
        >
          <SetupCommand
            copyLabel={intl.formatMessage(
              messages.copyOpenShellServiceAccountCommands,
            )}
            script={openShellScript}
          />
        </ExpandableSection>
      </StackItem>
      <StackItem>
        <ExpandableSection
          isExpanded={isJwtExpanded}
          onToggle={(_event, expanded) => {
            setIsJwtExpanded(expanded);
          }}
          toggleText={intl.formatMessage(messages.exchangeCredentialsForJwt)}
          toggleWrapper="h3"
        >
          <SetupCommand
            copyLabel={intl.formatMessage(messages.copyJwtExchangeCommands)}
            script={jwtScript}
          />
        </ExpandableSection>
      </StackItem>
      {clientSecret ? (
        <StackItem>
          <Checkbox
            id={acknowledgementId}
            isChecked={isAcknowledged}
            label={intl.formatMessage(messages.acknowledgeSecretSaved)}
            onChange={(_event, checked) => {
              onAcknowledgedChange(checked);
            }}
          />
        </StackItem>
      ) : null}
    </Stack>
  );
}
