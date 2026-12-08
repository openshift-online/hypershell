import { CommandBlock } from "@openshift-online/hypershell-gateway-management-ui";
import {
  ClipboardCopy,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { useState } from "react";
import { useIntl, type IntlShape } from "react-intl";

import type { PlatformServiceAccountDetail } from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountDetailMessages as messages } from "./platform-service-account-detail-messages";
import { PlatformServiceAccountStatus } from "./platform-service-account-status";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";

const apiUrlMarker = "HYPERSHELL_API_URL";
const defaultApiUrl = "https://hypershell.example.com";

/** A localized date and time, or undefined for a missing or invalid value. */
export function formatAccountDateTime(
  intl: IntlShape,
  value: string | undefined,
): string | undefined {
  if (value === undefined || Number.isNaN(Date.parse(value))) {
    return undefined;
  }
  return intl.formatDate(value, { dateStyle: "medium", timeStyle: "short" });
}

/** The client secret file name used by the hsctl login command. */
function secretFileName(accountName: string): string {
  const safe = accountName.replace(/[^A-Za-z0-9_.-]+/gu, "-");
  return `./${safe}-client-secret`;
}

/** The `hsctl login` command of WEB-PSA-11; it never contains a secret. */
export function buildPlatformServiceAccountLoginCommand(
  apiUrl: string,
  clientId: string,
  accountName: string,
): string {
  return `hsctl login --url ${apiUrl} --client-id ${clientId} --client-secret-file ${secretFileName(accountName)}`;
}

function CopyableValue({
  copyLabel,
  label,
  value,
}: {
  copyLabel: string;
  label: string;
  value: string;
}) {
  const intl = useIntl();
  return (
    <ClipboardCopy
      clickTip={intl.formatMessage(messages.copied)}
      hoverTip={copyLabel}
      isReadOnly
      textAriaLabel={label}
      toggleAriaLabel={copyLabel}
    >
      {value}
    </ClipboardCopy>
  );
}

function LoginCommand({
  accountName,
  clientId,
}: {
  accountName: string;
  clientId: string;
}) {
  const intl = useIntl();
  const [apiUrl, setApiUrl] = useState(defaultApiUrl);
  return (
    <Stack hasGutter>
      <StackItem>
        <Title headingLevel="h3" size="md">
          {intl.formatMessage(messages.loginTitle)}
        </Title>
        <Content component="p">
          {intl.formatMessage(messages.loginHelp)}
        </Content>
      </StackItem>
      <StackItem>
        <CommandBlock
          copyAriaLabel={intl.formatMessage(messages.copyLoginCommand)}
          copyText={buildPlatformServiceAccountLoginCommand(
            apiUrl,
            clientId,
            accountName,
          )}
          labels={{ [apiUrlMarker]: intl.formatMessage(messages.apiUrlField) }}
          markers={[apiUrlMarker]}
          onFieldChange={(_marker, value) => {
            setApiUrl(value);
          }}
          templateCommand={buildPlatformServiceAccountLoginCommand(
            apiUrlMarker,
            clientId,
            accountName,
          )}
          values={{ [apiUrlMarker]: apiUrl }}
        />
      </StackItem>
    </Stack>
  );
}

/** The Details tab: About and Connection (WEB-PSA-17). */
export function PlatformServiceAccountDetailsTab({
  account,
}: {
  account: PlatformServiceAccountDetail;
}) {
  const intl = useIntl();
  const provisioning = account.status === "provisioning";
  const unknown = intl.formatMessage(sharedMessages.unknownValue);
  const notSet = intl.formatMessage(sharedMessages.notSet);
  const availableLater = intl.formatMessage(messages.availableWhenProvisioned);
  const { connection } = account;
  const clientId = connection.clientId ?? account.clientId;
  const lifetime = connection.accessTokenLifetimeSeconds;
  const createdAt = formatAccountDateTime(intl, account.createdAt) ?? unknown;
  const secretGeneratedAt =
    formatAccountDateTime(intl, account.secretGeneratedAt) ??
    (provisioning ? availableLater : unknown);

  const copyable = (
    value: string | undefined,
    label: string,
    copyLabel: string,
  ) =>
    value ? (
      <CopyableValue copyLabel={copyLabel} label={label} value={value} />
    ) : (
      unknown
    );

  return (
    <Stack hasGutter>
      <StackItem>
        <Title headingLevel="h2" size="lg">
          {intl.formatMessage(messages.aboutTitle)}
        </Title>
      </StackItem>
      <StackItem>
        <DescriptionList isHorizontal>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.description)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {account.description?.trim() ? account.description : notSet}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.costCenter)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {account.costCenter?.trim() ? account.costCenter : notSet}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.status)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              <PlatformServiceAccountStatus status={account.status} />
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.platformRole)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {intl.formatMessage(messages.platformRoleValue)}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.created)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {createdAt}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.secretGenerated)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {secretGeneratedAt}
            </DescriptionListDescription>
          </DescriptionListGroup>
        </DescriptionList>
      </StackItem>
      <StackItem>
        <Title headingLevel="h2" size="lg">
          {intl.formatMessage(messages.connectionTitle)}
        </Title>
        <Content component="p">
          {intl.formatMessage(messages.connectionIntro)}
        </Content>
      </StackItem>
      <StackItem>
        <DescriptionList isHorizontal>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.clientId)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {provisioning
                ? availableLater
                : copyable(
                    clientId,
                    intl.formatMessage(messages.clientId),
                    intl.formatMessage(messages.copyClientId),
                  )}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.tokenEndpoint)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {copyable(
                connection.tokenEndpoint,
                intl.formatMessage(messages.tokenEndpoint),
                intl.formatMessage(messages.copyTokenEndpoint),
              )}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.issuer)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {copyable(
                connection.issuer,
                intl.formatMessage(messages.issuer),
                intl.formatMessage(messages.copyIssuer),
              )}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.managementScope)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {connection.managementScope ?? unknown}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.tokenLifetime)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {lifetime === undefined
                ? unknown
                : intl.formatMessage(messages.tokenLifetimeValue, {
                    minutes: lifetime / 60,
                    seconds: lifetime,
                  })}
            </DescriptionListDescription>
          </DescriptionListGroup>
        </DescriptionList>
      </StackItem>
      {!provisioning && clientId ? (
        <StackItem>
          <LoginCommand accountName={account.name} clientId={clientId} />
        </StackItem>
      ) : null}
    </Stack>
  );
}
