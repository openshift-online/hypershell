import {
  Breadcrumb,
  BreadcrumbItem,
  Content,
  PageSection,
  Title,
} from "@patternfly/react-core";
import type { ReactNode } from "react";
import { FormattedMessage, useIntl } from "react-intl";
import { Link } from "react-router";

import { routePaths } from "../../../shared/routes";
import { messages } from "../../i18n/messages";
import { docsMessages } from "./docs-messages";
import styles from "./docs-page.module.css";

/**
 * Calm docs page frame: one readable column no wider than 760 CSS pixels with
 * a title and a one-line subtitle (WEB-UDOC-04). Article pages show a
 * breadcrumb to the docs home above the title; the docs home shows none.
 */
export function DocsArticle({
  children,
  metadata,
  showBreadcrumb = true,
  subtitle,
  title,
}: {
  children: ReactNode;
  metadata?: ReactNode;
  showBreadcrumb?: boolean;
  subtitle: ReactNode;
  title: ReactNode;
}) {
  const intl = useIntl();
  return (
    <PageSection>
      <article className={styles.column}>
        {showBreadcrumb ? (
          <Breadcrumb
            aria-label={intl.formatMessage(messages.breadcrumbLabel)}
            className="pf-v6-u-mb-md"
          >
            <BreadcrumbItem
              render={({ className }) => (
                <Link className={className} to={routePaths.docs}>
                  <FormattedMessage {...docsMessages.pageTitleHome} />
                </Link>
              )}
            />
            <BreadcrumbItem
              isActive
              render={({ ariaCurrent, className }) => (
                <span aria-current={ariaCurrent} className={className}>
                  {title}
                </span>
              )}
            />
          </Breadcrumb>
        ) : null}
        <Title headingLevel="h1" size="2xl">
          {title}
        </Title>
        <Content className={styles.subtitle} component="p">
          {subtitle}
        </Content>
        {metadata}
        {children}
      </article>
    </PageSection>
  );
}
