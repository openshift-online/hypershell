import { Button, Flex, FlexItem } from "@patternfly/react-core";
import { ExternalLinkAltIcon } from "@patternfly/react-icons";
import type { ReactNode } from "react";
import { defineMessages, FormattedMessage, useIntl } from "react-intl";

import type { RepositorySourceLinks } from "../application/repository-source-links";
import styles from "./repository-source-file.module.css";

/** Copy of the repository source file links (WEB-UIEX-10). */
const messages = defineMessages({
  declaredIn: {
    id: "app.repositorySourceFile.declaredIn",
    defaultMessage: "Declared in {path}",
    description:
      "Names the repository file that declares an imported resource. path is the repository-relative path, shown as code; it is data and is not translated.",
  },
  noDeclaringFile: {
    id: "app.repositorySourceFile.noDeclaringFile",
    defaultMessage:
      "No file of the repository declares this resource, for example because a remote base or a generator produces it.",
    description:
      "Shown for an imported resource whose declaration has no file in the repository, before the link that views the import root.",
  },
  viewFile: {
    id: "app.repositorySourceFile.viewFile",
    defaultMessage: "View file",
    description:
      "Visible text of the link that opens the declaring file at the imported commit in the repository.",
  },
  viewFileAriaLabel: {
    id: "app.repositorySourceFile.viewFileAriaLabel",
    defaultMessage: "View file {path} in the repository (opens in a new tab)",
    description:
      "Accessible name of the link that opens the declaring file at the imported commit. path is the repository-relative path of the file and is data.",
  },
  editFile: {
    id: "app.repositorySourceFile.editFile",
    defaultMessage: "Edit file",
    description:
      "Visible text of the link that opens the declaring file for editing on the default branch of the repository.",
  },
  editFileAriaLabel: {
    id: "app.repositorySourceFile.editFileAriaLabel",
    defaultMessage: "Edit file {path} in the repository (opens in a new tab)",
    description:
      "Accessible name of the link that opens the declaring file for editing on the default branch. path is the repository-relative path of the file and is data.",
  },
  viewImportRoot: {
    id: "app.repositorySourceFile.viewImportRoot",
    defaultMessage: "View import root",
    description:
      "Visible text of the link that opens the import root directory of the repository at the imported commit.",
  },
  viewImportRootAriaLabel: {
    id: "app.repositorySourceFile.viewImportRootAriaLabel",
    defaultMessage:
      "View import root {importRoot} in the repository (opens in a new tab)",
    description:
      "Accessible name of the link that opens the import root directory at the imported commit. importRoot is a repository path and is data.",
  },
});

/** An external link with the treatment of WEB-PSA-10. */
function SourceLink({
  ariaLabel,
  children,
  href,
}: {
  ariaLabel: string;
  children: ReactNode;
  href: string;
}) {
  return (
    <Button
      aria-label={ariaLabel}
      component="a"
      href={href}
      icon={<ExternalLinkAltIcon />}
      iconPosition="end"
      isInline
      rel="noopener noreferrer"
      target="_blank"
      variant="link"
    >
      {children}
    </Button>
  );
}

export interface RepositorySourceFileProps {
  /** The output of `buildRepositorySourceLinks` (WEB-UIEX-10). */
  links: RepositorySourceLinks;
}

/**
 * The path and the links of the file that declares an imported resource
 * (WEB-UIEX-10): the path as code, then the view link and the edit link; or
 * the view link of the import root when no file declares the resource; or
 * nothing. It fetches nothing and builds no URL.
 */
export function RepositorySourceFile({ links }: RepositorySourceFileProps) {
  const intl = useIntl();
  if (links.kind === "none") {
    return null;
  }
  if (links.kind === "import_root") {
    return (
      <Flex
        alignItems={{ default: "alignItemsBaseline" }}
        flexWrap={{ default: "wrap" }}
        spaceItems={{ default: "spaceItemsSm" }}
      >
        <FlexItem className={styles.path}>
          {intl.formatMessage(messages.noDeclaringFile)}
        </FlexItem>
        <FlexItem>
          <SourceLink
            ariaLabel={intl.formatMessage(messages.viewImportRootAriaLabel, {
              importRoot: links.importRoot,
            })}
            href={links.viewUrl}
          >
            {intl.formatMessage(messages.viewImportRoot)}
          </SourceLink>
        </FlexItem>
      </Flex>
    );
  }
  return (
    <Flex
      alignItems={{ default: "alignItemsBaseline" }}
      flexWrap={{ default: "wrap" }}
      spaceItems={{ default: "spaceItemsSm" }}
    >
      <FlexItem className={styles.path}>
        <FormattedMessage
          {...messages.declaredIn}
          values={{ path: <code>{links.path}</code> }}
        />
      </FlexItem>
      {links.viewUrl === null ? null : (
        <FlexItem>
          <SourceLink
            ariaLabel={intl.formatMessage(messages.viewFileAriaLabel, {
              path: links.path,
            })}
            href={links.viewUrl}
          >
            {intl.formatMessage(messages.viewFile)}
          </SourceLink>
        </FlexItem>
      )}
      {links.editUrl === null ? null : (
        <FlexItem>
          <SourceLink
            ariaLabel={intl.formatMessage(messages.editFileAriaLabel, {
              path: links.path,
            })}
            href={links.editUrl}
          >
            {intl.formatMessage(messages.editFile)}
          </SourceLink>
        </FlexItem>
      )}
    </Flex>
  );
}
