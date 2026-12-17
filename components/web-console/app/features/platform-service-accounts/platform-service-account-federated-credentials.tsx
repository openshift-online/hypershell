import { CiSubjectPresentation } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Card,
  CardBody,
  CardHeader,
  CardTitle,
  Content,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  Title,
} from "@patternfly/react-core";
import { Table, Tbody, Td, Th, Thead, Tr } from "@patternfly/react-table";
import { useIntl } from "react-intl";

import type { PlatformServiceAccount } from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountDetailMessages as messages } from "./platform-service-account-detail-messages";
import { PlatformServiceAccountSourceFile } from "./platform-service-account-source-file";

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
            variant={EmptyStateVariant.sm}
          >
            <EmptyStateBody>
              {intl.formatMessage(messages.federatedEmptyBody)}
              <PlatformServiceAccountSourceFile account={account} />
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
                    <CiSubjectPresentation subject={credential.subject} />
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
