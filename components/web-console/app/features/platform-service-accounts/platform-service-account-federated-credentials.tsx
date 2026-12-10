import {
  Card,
  CardBody,
  CardHeader,
  CardTitle,
  Content,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  List,
  ListItem,
  Title,
} from "@patternfly/react-core";
import { Table, Tbody, Td, Th, Thead, Tr } from "@patternfly/react-table";
import type { IntlShape, MessageDescriptor } from "react-intl";
import { useIntl } from "react-intl";

import {
  platformServiceAccountFederatedSubjectKeys,
  type PlatformServiceAccount,
  type PlatformServiceAccountFederatedSubjectEntry,
  type PlatformServiceAccountFederatedSubjectKey,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountDetailMessages as messages } from "./platform-service-account-detail-messages";

const subjectLabels: Record<
  PlatformServiceAccountFederatedSubjectKey,
  MessageDescriptor
> = {
  environment: messages.subjectEnvironment,
  project_path: messages.subjectProjectPath,
  ref: messages.subjectRef,
  ref_protected: messages.subjectRefProtected,
  repository: messages.subjectRepository,
  workflow_ref: messages.subjectWorkflowRef,
};

function knownSubjectKey(
  key: string,
): PlatformServiceAccountFederatedSubjectKey | undefined {
  return platformServiceAccountFederatedSubjectKeys.find(
    (known) => known === key,
  );
}

function subjectOrder(key: string): number {
  const known = knownSubjectKey(key);
  return known === undefined
    ? platformServiceAccountFederatedSubjectKeys.length
    : platformServiceAccountFederatedSubjectKeys.indexOf(known);
}

export interface PlatformServiceAccountSubjectLine {
  key: string;
  label: string;
  value: string;
}

/**
 * The Subject cell lines of WEB-PSA-25: the known keys in the order of
 * PLAT-DATA-25, then any unknown key in API order with its key name as the
 * label. Booleans are a localized yes or no, never the raw value.
 */
export function platformServiceAccountSubjectLines(
  intl: IntlShape,
  subject: readonly PlatformServiceAccountFederatedSubjectEntry[],
): PlatformServiceAccountSubjectLine[] {
  return subject
    .map((entry, index) => ({ entry, index }))
    .sort(
      (left, right) =>
        subjectOrder(left.entry.key) - subjectOrder(right.entry.key) ||
        left.index - right.index,
    )
    .map(({ entry }) => {
      const known = knownSubjectKey(entry.key);
      const value =
        typeof entry.value === "boolean"
          ? intl.formatMessage(
              entry.value ? messages.subjectYes : messages.subjectNo,
            )
          : entry.value;
      return {
        key: entry.key,
        label:
          known === undefined
            ? entry.key
            : intl.formatMessage(subjectLabels[known]),
        value,
      };
    });
}

/**
 * The Federated credentials section of a repository-managed account
 * (WEB-PSA-25). It replaces the Connection section, lists the credentials in
 * API order without paging, and shows no `hsctl login` command.
 */
export function PlatformServiceAccountFederatedCredentials({
  account,
}: {
  account: PlatformServiceAccount;
}) {
  const intl = useIntl();
  const credentials = account.federatedCredentials;
  const nameLabel = intl.formatMessage(messages.federatedColumnName);
  const providerLabel = intl.formatMessage(messages.federatedColumnProvider);
  const subjectLabel = intl.formatMessage(messages.federatedColumnSubject);
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <Title headingLevel="h2" size="xl">
            {intl.formatMessage(messages.federatedTitle)}
          </Title>
        </CardTitle>
        <Content component="p">
          {intl.formatMessage(messages.federatedIntro)}
        </Content>
      </CardHeader>
      <CardBody>
        {credentials.length === 0 ? (
          <EmptyState
            headingLevel="h3"
            titleText={intl.formatMessage(messages.federatedEmptyTitle)}
            variant={EmptyStateVariant.xs}
          >
            <EmptyStateBody>
              {intl.formatMessage(messages.federatedEmptyBody)}
            </EmptyStateBody>
          </EmptyState>
        ) : (
          <Table
            aria-label={intl.formatMessage(messages.federatedTableLabel, {
              accountName: account.name,
            })}
            variant="compact"
          >
            <Thead>
              <Tr>
                <Th>{nameLabel}</Th>
                <Th>{providerLabel}</Th>
                <Th>{subjectLabel}</Th>
              </Tr>
            </Thead>
            <Tbody>
              {credentials.map((credential, index) => (
                <Tr key={`${credential.name}-${String(index)}`}>
                  <Td dataLabel={nameLabel}>{credential.name}</Td>
                  <Td dataLabel={providerLabel}>{credential.provider}</Td>
                  <Td dataLabel={subjectLabel} modifier="breakWord">
                    <List isPlain>
                      {platformServiceAccountSubjectLines(
                        intl,
                        credential.subject,
                      ).map((line) => (
                        <ListItem key={line.key}>
                          {intl.formatMessage(messages.subjectEntry, {
                            label: line.label,
                            value: line.value,
                          })}
                        </ListItem>
                      ))}
                    </List>
                  </Td>
                </Tr>
              ))}
            </Tbody>
          </Table>
        )}
      </CardBody>
    </Card>
  );
}
