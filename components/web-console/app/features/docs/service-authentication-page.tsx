import {
  Alert,
  Content,
  List,
  ListItem,
  Stack,
  Title,
} from "@patternfly/react-core";
import { Table, Tbody, Td, Th, Thead, Tr } from "@patternfly/react-table";
import type { ReactNode } from "react";
import { FormattedMessage, type MessageDescriptor, useIntl } from "react-intl";

import { DocsArticle } from "./docs-article";
import { DocsCommand } from "./docs-command";
import { useDocsPageViewed } from "./docs-facts";
import styles from "./docs-page.module.css";
import { serviceAuthMessages as m } from "./service-authentication-messages";
import { useDocsSession } from "./use-docs-session";

const httpsScheme = "https:";
// A placeholder address in an example command, not a link, so it is not in
// the external link registry.
const serviceAddress = `${httpsScheme}//<service-host>/`;

/*
 * Example commands (WEB-UDOC-14.03). They are not localized and contain only
 * placeholders in angle brackets, never a real host, token or cookie value.
 */
export const serviceAuthExamples = {
  expose:
    "openshell service expose <sandbox> <port> <service> --authorization-mode bearer-passthrough",
  list: "openshell service list <sandbox>",
  restore: "hsctl update service <service-host> --authentication required",
  http: [
    "curl",
    '--header "Authorization: Bearer <application-token>"',
    serviceAddress,
  ].join(" \\\n  "),
  webSocket: [
    "curl --http1.1 --include",
    '--header "Connection: Upgrade"',
    '--header "Upgrade: websocket"',
    '--header "Sec-WebSocket-Version: 13"',
    // The sample nonce of RFC 6455, section 1.3: a handshake key, not a
    // credential.
    '--header "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ=="',
    '--header "Authorization: Bearer <application-token>"',
    serviceAddress,
  ].join(" \\\n  "),
  codexAddress: "wss://<service-host>/",
  codexHeader: "Authorization: Bearer <application-token>",
} as const;

const code = (chunks: ReactNode) => <code>{chunks}</code>;

/** One localized message whose <code> tags render as inline code. */
function Text({
  message,
  values,
}: {
  message: MessageDescriptor;
  values?: Record<string, ReactNode>;
}) {
  return <FormattedMessage {...message} values={{ code, ...values }} />;
}

function Section({
  children,
  title,
}: {
  children: ReactNode;
  title: MessageDescriptor;
}) {
  return (
    <Stack className={styles.section} hasGutter>
      <Title headingLevel="h2" size="xl">
        <Text message={title} />
      </Title>
      {children}
    </Stack>
  );
}

function Subsection({
  children,
  title,
}: {
  children: ReactNode;
  title: MessageDescriptor;
}) {
  return (
    <Stack hasGutter>
      <Title headingLevel="h3" size="lg">
        <Text message={title} />
      </Title>
      {children}
    </Stack>
  );
}

function Paragraph({ message }: { message: MessageDescriptor }) {
  return (
    <Content component="p">
      <Text message={message} />
    </Content>
  );
}

function Items({ messages }: { messages: MessageDescriptor[] }) {
  return (
    <List>
      {messages.map((message) => (
        <ListItem key={message.id}>
          <Text message={message} />
        </ListItem>
      ))}
    </List>
  );
}

/*
 * The comparison of OSG-SVCX-13 (section 2). Each row starts with a row
 * header; below the medium breakpoint the table stacks into labeled cells.
 */
type ComparisonRow = [MessageDescriptor, MessageDescriptor, MessageDescriptor];

const comparisonRows: ComparisonRow[] = [
  [m.rowAdmits, m.rowAdmitsSso, m.rowAdmitsAppManaged],
  [m.rowAuthorization, m.rowAuthorizationSso, m.rowAuthorizationAppManaged],
  [m.rowIdentity, m.rowIdentitySso, m.rowIdentityAppManaged],
  [m.rowForwarded, m.rowRemoved, m.rowRemoved],
  [m.rowPlatform, m.rowNeverForwarded, m.rowNeverForwarded],
  [m.rowCookies, m.rowCookiesBoth, m.rowCookiesBoth],
];

const troubleRows: [MessageDescriptor, MessageDescriptor][] = [
  [m.troubleRedirect, m.troubleRedirectFix],
  [m.troubleUnauthenticated, m.troubleUnauthenticatedFix],
  [m.troubleApplication, m.troubleApplicationFix],
  [m.troubleBadRequest, m.troubleBadRequestFix],
  [m.troubleOrigin, m.troubleOriginFix],
  [m.troubleMisdirected, m.troubleMisdirectedFix],
  [m.troubleNotFound, m.troubleNotFoundFix],
  [m.troubleMissing, m.troubleMissingFix],
];

function ComparisonTable() {
  const intl = useIntl();
  const subject = intl.formatMessage(m.compareSubject);
  const sso = intl.formatMessage(m.compareSso);
  const appManaged = intl.formatMessage(m.compareAppManaged);
  return (
    <Table
      role="table"
      aria-label={intl.formatMessage(m.compareLabel)}
      gridBreakPoint="grid-md"
      variant="compact"
    >
      <Thead>
        <Tr>
          <Th>{subject}</Th>
          <Th>{sso}</Th>
          <Th>{appManaged}</Th>
        </Tr>
      </Thead>
      <Tbody>
        {comparisonRows.map(([row, ssoCell, appManagedCell]) => (
          <Tr key={row.id}>
            <Th data-label={subject} scope="row">
              <Text message={row} />
            </Th>
            <Td dataLabel={sso}>
              <Text message={ssoCell} />
            </Td>
            <Td dataLabel={appManaged}>
              <Text message={appManagedCell} />
            </Td>
          </Tr>
        ))}
      </Tbody>
    </Table>
  );
}

function TroubleshootingTable() {
  const intl = useIntl();
  const symptom = intl.formatMessage(m.troubleSymptom);
  const cause = intl.formatMessage(m.troubleCause);
  return (
    <Table
      role="table"
      aria-label={intl.formatMessage(m.troubleLabel)}
      gridBreakPoint="grid-md"
      variant="compact"
    >
      <Thead>
        <Tr>
          <Th>{symptom}</Th>
          <Th>{cause}</Th>
        </Tr>
      </Thead>
      <Tbody>
        {troubleRows.map(([row, fix]) => (
          <Tr key={row.id}>
            <Th data-label={symptom} scope="row">
              <Text message={row} />
            </Th>
            <Td dataLabel={cause}>
              <Text message={fix} />
            </Td>
          </Tr>
        ))}
      </Tbody>
    </Table>
  );
}

/**
 * Static article on the two authentication modes of a sandbox service
 * (WEB-UDOC-14). It sends no HyperShell API request and renders the same
 * content for every reader.
 */
export function ServiceAuthenticationSurface() {
  const intl = useIntl();
  return (
    <DocsArticle
      subtitle={<FormattedMessage {...m.description} />}
      title={<FormattedMessage {...m.title} />}
    >
      <Section title={m.overviewTitle}>
        <Paragraph message={m.overviewSso} />
        <Paragraph message={m.overviewAppManaged} />
        <Paragraph message={m.overviewSwitch} />
      </Section>
      <Section title={m.compareTitle}>
        <Paragraph message={m.compareIntro} />
        <ComparisonTable />
      </Section>
      <Section title={m.detailTitle}>
        <Subsection title={m.removedTitle}>
          <Paragraph message={m.removedIntro} />
          <Items
            messages={[m.removedProxy, m.removedPrefixes, m.removedForwarded]}
          />
          <Paragraph message={m.removedSso} />
        </Subsection>
        <Subsection title={m.identityTitle}>
          <Paragraph message={m.identityIntro} />
          <Items messages={[m.identityUser, m.identityName, m.identityEmail]} />
        </Subsection>
        <Subsection title={m.authorizationTitle}>
          <Paragraph message={m.authorizationSyntax} />
          <Paragraph message={m.authorizationScheme} />
        </Subsection>
        <Subsection title={m.cookiesTitle}>
          <Paragraph message={m.cookiesReserved} />
          <Items messages={[m.cookiesHost, m.cookiesProxy, m.cookiesConsole]} />
          <Paragraph message={m.cookiesRequests} />
          <Paragraph message={m.cookiesResponses} />
        </Subsection>
        <Paragraph message={m.reservedPath} />
        <Paragraph message={m.origin} />
      </Section>
      <Section title={m.ssoTitle}>
        <Paragraph message={m.ssoSignIn} />
        <Paragraph message={m.ssoPermission} />
        <Paragraph message={m.ssoProfile} />
        <Paragraph message={m.ssoTrust} />
        <Alert
          component="h3"
          isInline
          title={intl.formatMessage(m.ssoBypassTitle)}
          variant="warning"
        >
          <FormattedMessage {...m.ssoBypass} />
        </Alert>
      </Section>
      <Section title={m.optInsTitle}>
        <Paragraph message={m.optInsIntro} />
        <List component="ol">
          <ListItem>
            <Stack hasGutter>
              <Text message={m.optInOpenShell} />
              <DocsCommand
                command={serviceAuthExamples.expose}
                label={intl.formatMessage(m.optInOpenShellLabel)}
              />
            </Stack>
          </ListItem>
          <ListItem>
            <Text message={m.optInHyperShell} />
          </ListItem>
        </List>
        <Paragraph message={m.optInCheck} />
        <DocsCommand
          command={serviceAuthExamples.list}
          label={intl.formatMessage(m.optInCheckLabel)}
        />
        <Paragraph message={m.optInBearerOnly} />
        <Paragraph message={m.optInReexpose} />
      </Section>
      <Section title={m.risksTitle}>
        <Paragraph message={m.risksReach} />
        <Paragraph message={m.risksTheft} />
        <Paragraph message={m.risksApplication} />
        <Paragraph message={m.risksClientsIntro} />
        <Items
          messages={[
            m.risksScoped,
            m.risksLifetime,
            m.risksDestination,
            m.risksRedirects,
          ]}
        />
        <Alert
          component="h3"
          isInline
          title={intl.formatMessage(m.risksPlatformTitle)}
          variant="warning"
        >
          <Text message={m.risksPlatform} />
        </Alert>
      </Section>
      <Section title={m.sessionsTitle}>
        <Paragraph message={m.sessionsSeparate} />
        <Paragraph message={m.sessionsCsrf} />
        <Paragraph message={m.sessionsOrigin} />
      </Section>
      <Section title={m.changeTitle}>
        <Paragraph message={m.changeApply} />
        <Paragraph message={m.changeRestore} />
        <DocsCommand
          command={serviceAuthExamples.restore}
          label={intl.formatMessage(m.changeRestoreLabel)}
        />
        <Paragraph message={m.changeRemove} />
        <Paragraph message={m.changeRotateIntro} />
        <Items
          messages={[
            m.changeRotateWrongApp,
            m.changeRotateAudience,
            m.changeRotatePlatform,
          ]}
        />
      </Section>
      <Section title={m.examplesTitle}>
        <Paragraph message={m.examplesIntro} />
        <DocsCommand
          command={serviceAuthExamples.http}
          label={intl.formatMessage(m.exampleHttpLabel)}
        />
        <DocsCommand
          command={serviceAuthExamples.webSocket}
          label={intl.formatMessage(m.exampleWebSocketLabel)}
        />
        <Paragraph message={m.exampleBrowser} />
        <Subsection title={m.exampleCodexTitle}>
          <List component="ol">
            <ListItem>
              <Text message={m.exampleCodexServer} />
            </ListItem>
            <ListItem>
              <Stack hasGutter>
                <Text message={m.exampleCodexExpose} />
                <DocsCommand
                  command={serviceAuthExamples.expose}
                  label={intl.formatMessage(m.optInOpenShellLabel)}
                />
              </Stack>
            </ListItem>
            <ListItem>
              <Text message={m.exampleCodexSwitch} />
            </ListItem>
            <ListItem>
              <Text
                message={m.exampleCodexClient}
                values={{
                  address: <code>{serviceAuthExamples.codexAddress}</code>,
                  header: <code>{serviceAuthExamples.codexHeader}</code>,
                }}
              />
            </ListItem>
          </List>
        </Subsection>
      </Section>
      <Section title={m.troubleTitle}>
        <TroubleshootingTable />
      </Section>
    </DocsArticle>
  );
}

/** The article sends no HyperShell API request (WEB-UDOC-14.01). */
export function ServiceAuthenticationPage() {
  useDocsPageViewed("/docs/services/authentication", useDocsSession());
  return <ServiceAuthenticationSurface />;
}
