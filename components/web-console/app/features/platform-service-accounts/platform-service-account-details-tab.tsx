import {
  CommandBlock,
  externalLinkUrls,
  formatDateTime,
  parseDateValue,
  shellArgument,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Card,
  CardBody,
  CardHeader,
  CardTitle,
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

import {
  isRepositoryManagedPlatformServiceAccount,
  type PlatformServiceAccountDetail,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountDetailMessages as messages } from "./platform-service-account-detail-messages";
import { PlatformServiceAccountFederatedCredentials } from "./platform-service-account-federated-credentials";
import { PlatformServiceAccountStatus } from "./platform-service-account-status";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";

const apiUrlMarker = "HYPERSHELL_API_URL";
const defaultApiUrl = externalLinkUrls.hyperShellApiUrlPlaceholder;

/**
 * A localized date and time with the time zone (WEB-I18N-01), or undefined for
 * a missing or invalid value so that the caller can choose its fallback.
 */
export function formatAccountDateTime(
  intl: IntlShape,
  value: string | undefined,
): string | undefined {
  const date = parseDateValue(value);
  return date === undefined ? undefined : formatDateTime(intl, date);
}

/** The client secret file read by the hsctl login command (WEB-PSA-11). */
export const platformServiceAccountSecretFile = "./client-secret";

/**
 * The `hsctl login` command of WEB-PSA-11, shared by the Details tab and the
 * one-time secret dialog. The client ID is shell-quoted; the command never
 * contains a secret.
 */
export function buildPlatformServiceAccountLoginCommand(
  apiUrl: string,
  clientId: string,
): string {
  return [
    "hsctl login",
    `--url ${apiUrl}`,
    `--client-id ${shellArgument(clientId)}`,
    `--client-secret-file ${platformServiceAccountSecretFile}`,
  ].join(" ");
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

function LoginCommand({ clientId }: { clientId: string }) {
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
          copyText={buildPlatformServiceAccountLoginCommand(apiUrl, clientId)}
          labels={{ [apiUrlMarker]: intl.formatMessage(messages.apiUrlField) }}
          markers={[apiUrlMarker]}
          onFieldChange={(_marker, value) => {
            setApiUrl(value);
          }}
          templateCommand={buildPlatformServiceAccountLoginCommand(
            apiUrlMarker,
            clientId,
          )}
          values={{ [apiUrlMarker]: apiUrl }}
        />
      </StackItem>
    </Stack>
  );
}

/**
 * The Details tab: About and Connection (WEB-PSA-17). A repository-managed
 * account shows Federated credentials in place of Connection (WEB-PSA-25).
 */
export function PlatformServiceAccountDetailsTab({
  account,
}: {
  account: PlatformServiceAccountDetail;
}) {
  const intl = useIntl();
  const provisioning = account.status === "provisioning";
  const repositoryManaged = isRepositoryManagedPlatformServiceAccount(account);
  const unknown = intl.formatMessage(sharedMessages.unknownValue);
  const notSet = intl.formatMessage(sharedMessages.notSet);
  const availableLater = intl.formatMessage(messages.availableWhenProvisioned);
  const { connection } = account;
  const clientId = connection.clientId ?? account.clientId;
  const lifetime = connection.accessTokenLifetimeSeconds;
  const createdAt = formatDateTime(intl, account.createdAt);
  const secretGeneratedAt = repositoryManaged
    ? intl.formatMessage(messages.noClientSecret)
    : (formatAccountDateTime(intl, account.secretGeneratedAt) ??
      (provisioning ? availableLater : unknown));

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
        <Card>
          <CardHeader>
            <CardTitle>
              <Title headingLevel="h2" size="xl">
                {intl.formatMessage(messages.aboutTitle)}
              </Title>
            </CardTitle>
          </CardHeader>
          <CardBody>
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
          </CardBody>
        </Card>
      </StackItem>
      {repositoryManaged ? (
        <StackItem>
          <PlatformServiceAccountFederatedCredentials account={account} />
        </StackItem>
      ) : (
        <StackItem>
          <Card>
            <CardHeader>
              <CardTitle>
                <Title headingLevel="h2" size="xl">
                  {intl.formatMessage(messages.connectionTitle)}
                </Title>
              </CardTitle>
              <Content component="p">
                {intl.formatMessage(messages.connectionIntro)}
              </Content>
            </CardHeader>
            <CardBody>
              <Stack hasGutter>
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
                              seconds: intl.formatNumber(lifetime, {
                                style: "unit",
                                unit: "second",
                                unitDisplay: "long",
                              }),
                            })}
                      </DescriptionListDescription>
                    </DescriptionListGroup>
                  </DescriptionList>
                </StackItem>
                {!provisioning && clientId ? (
                  <StackItem>
                    <LoginCommand clientId={clientId} />
                  </StackItem>
                ) : null}
              </Stack>
            </CardBody>
          </Card>
        </StackItem>
      )}
    </Stack>
  );
}
