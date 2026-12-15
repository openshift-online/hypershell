import {
  CommandBlock,
  externalLinkUrls,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Button,
  Content,
  ExpandableSection,
  Flex,
  FlexItem,
  Icon,
  List,
  ListItem,
} from "@patternfly/react-core";
import { CodeBranchIcon, ExternalLinkAltIcon } from "@patternfly/react-icons";
import { useState } from "react";
import { useIntl, type MessageDescriptor } from "react-intl";

import type { RegistrationGuidance } from "../../application/repository-registrations/registration-guidance";
import type {
  RepositoryPullRequest,
  RepositoryRegistration,
} from "../../application/repository-registrations/repository-registration-types";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import { repositoryVerificationReasonExplanation } from "./repository-registration-status";

/** A link that opens in a new tab and says so (WEB-REPO-09, WEB-REPO-10). */
export function ExternalLink({
  ariaLabel,
  children,
  href,
  variant = "link",
}: Readonly<{
  ariaLabel: string;
  children: React.ReactNode;
  href: string;
  variant?: "link" | "secondary";
}>) {
  return (
    <Button
      aria-label={ariaLabel}
      component="a"
      href={href}
      icon={<ExternalLinkAltIcon />}
      iconPosition="end"
      isInline={variant === "link"}
      rel="noopener noreferrer"
      target="_blank"
      variant={variant}
    >
      {children}
    </Button>
  );
}

/** True for an `https` URL, the only scheme the console links (WEB-REPO-04). */
export function isHttpsUrl(value: string): boolean {
  try {
    return new URL(value).protocol === "https:";
  } catch {
    return false;
  }
}

/**
 * An open pull request as inline status (WEB-REPO-06). `title` and `author`
 * are rendered only as React text nodes, never as markup, and no link is
 * built from them.
 */
export function RepositoryPullRequestStatus({
  pullRequest,
}: Readonly<{ pullRequest: RepositoryPullRequest }>) {
  const intl = useIntl();
  const number = pullRequest.number;
  return (
    <Flex
      alignItems={{ default: "alignItemsFlexStart" }}
      flexWrap={{ default: "nowrap" }}
      gap={{ default: "gapSm" }}
    >
      <FlexItem>
        <Icon status="info">
          <CodeBranchIcon aria-hidden="true" />
        </Icon>
      </FlexItem>
      <FlexItem>
        <Content component="p">
          {intl.formatMessage(messages.pullRequestOpen, { number })}
          <>
            {" "}
            {isHttpsUrl(pullRequest.url) ? (
              <ExternalLink
                ariaLabel={intl.formatMessage(messages.externalLinkName, {
                  label: pullRequest.url,
                })}
                href={pullRequest.url}
              >
                {pullRequest.url}
              </ExternalLink>
            ) : (
              pullRequest.url
            )}
          </>
        </Content>
        <Content component="dl">
          <Content component="dt">
            {intl.formatMessage(messages.pullRequestTitle)}
          </Content>
          <Content component="dd">{pullRequest.title}</Content>
          <Content component="dt">
            {intl.formatMessage(messages.pullRequestAuthor)}
          </Content>
          <Content component="dd">{pullRequest.author}</Content>
        </Content>
        <Content component="p">
          {intl.formatMessage(messages.pullRequestMerge)}
        </Content>
      </FlexItem>
    </Flex>
  );
}

/**
 * A section that starts collapsed. It is controlled so that its toggle reports
 * `aria-expanded` from the first render: an uncontrolled PatternFly section
 * omits the attribute until the first click (WEB-REPO-10).
 */
function CollapsedSection({
  children,
  toggleText,
}: Readonly<{ children: React.ReactNode; toggleText: string }>) {
  const [isExpanded, setIsExpanded] = useState(false);
  return (
    <ExpandableSection
      isExpanded={isExpanded}
      onToggle={(_event, expanded) => {
        setIsExpanded(expanded);
      }}
      toggleText={toggleText}
    >
      {children}
    </ExpandableSection>
  );
}

function OwnersNote() {
  const intl = useIntl();
  return (
    <Content component="p">{intl.formatMessage(messages.ownersNote)}</Content>
  );
}

function EntryGuidance({
  entry,
  editLink,
}: Readonly<{ editLink: string; entry: string }>) {
  const intl = useIntl();
  return (
    <Flex direction={{ default: "column" }} gap={{ default: "gapSm" }}>
      <FlexItem>
        <Content component="p">{intl.formatMessage(messages.editText)}</Content>
      </FlexItem>
      <FlexItem>
        <CommandBlock
          copyAriaLabel={intl.formatMessage(messages.copyEntry)}
          copyText={entry}
        />
      </FlexItem>
      <FlexItem>
        <ExternalLink
          ariaLabel={intl.formatMessage(messages.externalLinkName, {
            label: intl.formatMessage(messages.openEditFile),
          })}
          href={editLink}
          variant="secondary"
        >
          {intl.formatMessage(messages.openEditFile)}
        </ExternalLink>
      </FlexItem>
    </Flex>
  );
}

const nextSteps: Readonly<Record<string, MessageDescriptor>> = {
  RepositoryAlreadyVerified: messages.nextStepRepositoryAlreadyVerified,
  RepositoryHostNotSupported: messages.nextStepRepositoryHostNotSupported,
  RepositoryNotFound: messages.nextStepRepositoryNotFound,
  RepositoryNotPublic: messages.nextStepRepositoryNotPublic,
  RepositoryOwnerChanged: messages.nextStepRepositoryOwnerChanged,
  RepositoryUrlNotCanonical: messages.nextStepRepositoryUrlNotCanonical,
};

/**
 * The content of the Verification section by guidance kind (WEB-REPO-06).
 * `verifyNow` is the Verify now control, or null when it is not offered. The
 * reason label and explanation are shown above it by the detail page.
 * `deleteAction` is the delete action of the `RepositoryNotFound` next step,
 * or null when the user may not delete the registration (WEB-REPO-14).
 */
export function RepositoryRegistrationGuidance({
  deleteAction = null,
  guidance,
  repository,
  verifyNow,
}: Readonly<{
  deleteAction?: React.ReactNode;
  guidance: RegistrationGuidance;
  repository: RepositoryRegistration;
  verifyNow: React.ReactNode;
}>) {
  const intl = useIntl();
  const reason = repository.verificationReason;
  const { editLink, entry, fileContent, kind, newFileLink } = guidance;

  if (
    (kind === "add_file" || kind === "change_file") &&
    fileContent !== null &&
    entry !== null &&
    editLink !== null &&
    newFileLink !== null
  ) {
    if (kind === "change_file") {
      return (
        <Flex direction={{ default: "column" }} gap={{ default: "gapMd" }}>
          {reason === "InvalidRegistrationFile" ? (
            <FlexItem>
              <Content component="p">
                {intl.formatMessage(messages.invalidFileText)}
              </Content>
            </FlexItem>
          ) : null}
          {reason === "NoValidOwner" ? (
            <FlexItem>
              <Content component="p">
                {intl.formatMessage(messages.noValidOwnerText)}
              </Content>
            </FlexItem>
          ) : null}
          <FlexItem>
            <EntryGuidance editLink={editLink} entry={entry} />
          </FlexItem>
          {reason === "InvalidRegistrationFile" ? (
            <FlexItem>
              <CollapsedSection
                toggleText={intl.formatMessage(messages.validFileToggle)}
              >
                <CommandBlock
                  copyAriaLabel={intl.formatMessage(messages.copyFileContent)}
                  copyText={fileContent}
                />
              </CollapsedSection>
            </FlexItem>
          ) : null}
          <FlexItem>
            <OwnersNote />
          </FlexItem>
          {verifyNow === null ? null : <FlexItem>{verifyNow}</FlexItem>}
        </Flex>
      );
    }
    return (
      <Flex direction={{ default: "column" }} gap={{ default: "gapMd" }}>
        <FlexItem>
          <List component="ol">
            <ListItem>
              <Flex
                direction={{ default: "column" }}
                gap={{ default: "gapSm" }}
              >
                <FlexItem>{intl.formatMessage(messages.stepAddFile)}</FlexItem>
                <FlexItem>
                  <CommandBlock
                    copyAriaLabel={intl.formatMessage(messages.copyFileContent)}
                    copyText={fileContent}
                  />
                </FlexItem>
              </Flex>
            </ListItem>
            <ListItem>
              <Flex
                direction={{ default: "column" }}
                gap={{ default: "gapSm" }}
              >
                <FlexItem>
                  {intl.formatMessage(messages.stepOpenNewFile)}
                </FlexItem>
                <FlexItem>
                  <ExternalLink
                    ariaLabel={intl.formatMessage(messages.externalLinkName, {
                      label: intl.formatMessage(messages.openNewFile),
                    })}
                    href={newFileLink}
                    variant="secondary"
                  >
                    {intl.formatMessage(messages.openNewFile)}
                  </ExternalLink>
                </FlexItem>
                <FlexItem>
                  <Content component="small">
                    {intl.formatMessage(messages.forkNote)}
                  </Content>
                </FlexItem>
              </Flex>
            </ListItem>
            <ListItem>
              <Flex
                direction={{ default: "column" }}
                gap={{ default: "gapSm" }}
              >
                <FlexItem>{intl.formatMessage(messages.stepVerify)}</FlexItem>
                {verifyNow === null ? null : <FlexItem>{verifyNow}</FlexItem>}
              </Flex>
            </ListItem>
          </List>
        </FlexItem>
        <FlexItem>
          <OwnersNote />
        </FlexItem>
        {reason === "AwaitingProof" ? (
          <FlexItem>
            <CollapsedSection
              toggleText={intl.formatMessage(messages.existingFileToggle)}
            >
              <EntryGuidance editLink={editLink} entry={entry} />
            </CollapsedSection>
          </FlexItem>
        ) : null}
      </Flex>
    );
  }

  let text: React.ReactNode = null;
  let extra: React.ReactNode = null;
  switch (kind) {
    case "hidden":
      text = intl.formatMessage(messages.hiddenText);
      break;
    case "not_read_yet":
      text = intl.formatMessage(messages.notReadYetText);
      break;
    case "disabled":
      text = intl.formatMessage(messages.disabledText);
      break;
    case "repository_problem": {
      const step = nextSteps[reason];
      text =
        step === undefined
          ? repositoryVerificationReasonExplanation(intl, reason)
          : intl.formatMessage(step);
      if (
        reason === "RepositoryUrlNotCanonical" &&
        repository.forgeFullName !== ""
      ) {
        const currentUrl = `${externalLinkUrls.gitHub}${repository.forgeFullName}`;
        extra = (
          <ExternalLink
            ariaLabel={intl.formatMessage(messages.externalLinkName, {
              label: currentUrl,
            })}
            href={currentUrl}
          >
            {currentUrl}
          </ExternalLink>
        );
      }
      if (reason === "RepositoryNotFound") {
        extra = deleteAction;
      }
      break;
    }
    case "verified":
      text = intl.formatMessage(messages.verifiedText);
      extra = (
        <>
          <Content component="p">
            {intl.formatMessage(messages.verifiedOwners, {
              owners:
                repository.owners.length === 0
                  ? intl.formatMessage(messages.noneValue)
                  : intl.formatList(repository.owners),
            })}
          </Content>
          <Content component="p">
            {intl.formatMessage(messages.verifiedCommit, {
              sha:
                repository.verifiedCommitSha === ""
                  ? intl.formatMessage(messages.noneValue)
                  : repository.verifiedCommitSha.slice(0, 12),
            })}
          </Content>
        </>
      );
      break;
    default:
      // Closed: the alert above says everything (WEB-REPO-06).
      return null;
  }
  return (
    <Flex direction={{ default: "column" }} gap={{ default: "gapMd" }}>
      <FlexItem>
        <Content component="p">{text}</Content>
        {extra}
      </FlexItem>
      {verifyNow === null ? null : <FlexItem>{verifyNow}</FlexItem>}
    </Flex>
  );
}
