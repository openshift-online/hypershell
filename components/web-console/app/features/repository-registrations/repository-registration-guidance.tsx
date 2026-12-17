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
  Stack,
  StackItem,
} from "@patternfly/react-core";
import { CodeBranchIcon, ExternalLinkAltIcon } from "@patternfly/react-icons";
import { useState } from "react";
import { FormattedMessage, useIntl, type MessageDescriptor } from "react-intl";

import {
  registrationFilePath,
  type RegistrationGuidance,
} from "../../application/repository-registrations/registration-guidance";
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
  variant?: "link" | "primary" | "secondary";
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

/**
 * The button and helper text of an ordered step, below its title (WEB-REPO-06,
 * "Steps"). The title is the first text node of the list item, so that the
 * list marker aligns with it; a block or flex container as the first child
 * would put the marker on an empty line. The body is a block below the title,
 * so it starts at the left edge of the title text, with the same small gap
 * above it as between its items.
 */
function StepBody({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <Flex
      className="pf-v6-u-mt-sm"
      direction={{ default: "column" }}
      gap={{ default: "gapSm" }}
    >
      {children}
    </Flex>
  );
}

function OwnersNote() {
  const intl = useIntl();
  return (
    <Content component="p">{intl.formatMessage(messages.ownersNote)}</Content>
  );
}

/**
 * The view link of the registration file (PLAT-DATA-45, "View link"). It uses
 * the `link` variant and comes before the edit link, in the reading order and
 * the focus order (WEB-REPO-06, "Links of the registration file").
 */
function ViewFileLink({ href }: Readonly<{ href: string }>) {
  const intl = useIntl();
  return (
    <ExternalLink
      ariaLabel={intl.formatMessage(messages.registrationFileLinkName, {
        label: intl.formatMessage(messages.openViewFile),
        path: registrationFilePath,
      })}
      href={href}
    >
      {intl.formatMessage(messages.openViewFile)}
    </ExternalLink>
  );
}

/** The edit link of the registration file (PLAT-DATA-45, "Edit link"). */
function EditFileLink({
  href,
  variant = "secondary",
}: Readonly<{ href: string; variant?: "link" | "secondary" }>) {
  const intl = useIntl();
  return (
    <ExternalLink
      ariaLabel={intl.formatMessage(messages.registrationFileLinkName, {
        label: intl.formatMessage(messages.openEditFile),
        path: registrationFilePath,
      })}
      href={href}
      variant={variant}
    >
      {intl.formatMessage(messages.openEditFile)}
    </ExternalLink>
  );
}

function EntryGuidance({
  entry,
  editLink,
  viewLink,
}: Readonly<{ editLink: string; entry: string; viewLink: string | null }>) {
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
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          flexWrap={{ default: "wrap" }}
          gap={{ default: "gapMd" }}
        >
          {viewLink === null ? null : (
            <FlexItem>
              <ViewFileLink href={viewLink} />
            </FlexItem>
          )}
          <FlexItem>
            <EditFileLink href={editLink} />
          </FlexItem>
        </Flex>
      </FlexItem>
    </Flex>
  );
}

/**
 * The registration file of a Verified registration (PLAT-DATA-45, "View
 * link"; WEB-REPO-06): the path as text, the view link at the verified commit,
 * and the edit link with the text that the owners change in that file. Each
 * link is shown only when the guidance gives it.
 */
function VerifiedFileLinks({
  editLink,
  viewLink,
}: Readonly<{ editLink: string | null; viewLink: string | null }>) {
  if (viewLink === null) {
    return null;
  }
  return (
    <Flex
      alignItems={{ default: "alignItemsBaseline" }}
      flexWrap={{ default: "wrap" }}
      gap={{ default: "gapSm" }}
    >
      <FlexItem>
        <FormattedMessage
          {...(editLink === null
            ? messages.verifiedFile
            : messages.verifiedFileOwnersChange)}
          values={{ path: <code>{registrationFilePath}</code> }}
        />
      </FlexItem>
      <FlexItem>
        <ViewFileLink href={viewLink} />
      </FlexItem>
      {editLink === null ? null : (
        <FlexItem>
          <EditFileLink href={editLink} variant="link" />
        </FlexItem>
      )}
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
  const { editLink, entry, fileContent, kind, newFileLink, viewLink } =
    guidance;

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
            <EntryGuidance
              editLink={editLink}
              entry={entry}
              viewLink={viewLink}
            />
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
      <Stack hasGutter>
        <StackItem>
          <List component="ol">
            <ListItem>
              {intl.formatMessage(messages.stepCreateFile)}
              <StepBody>
                <FlexItem>
                  <ExternalLink
                    ariaLabel={intl.formatMessage(
                      messages.registrationFileLinkName,
                      {
                        label: intl.formatMessage(messages.openNewFile),
                        path: registrationFilePath,
                      },
                    )}
                    href={newFileLink}
                    variant="primary"
                  >
                    {intl.formatMessage(messages.openNewFile)}
                  </ExternalLink>
                </FlexItem>
                <FlexItem>
                  <Content component="small">
                    {intl.formatMessage(messages.prefilledNote)}
                  </Content>
                </FlexItem>
                <FlexItem>
                  <Content component="small">
                    {intl.formatMessage(messages.forkNote)}
                  </Content>
                </FlexItem>
                <FlexItem>
                  <Content component="small">
                    {intl.formatMessage(messages.ownersNote)}
                  </Content>
                </FlexItem>
              </StepBody>
            </ListItem>
            <ListItem>
              {intl.formatMessage(messages.stepVerify)}
              {verifyNow === null ? null : (
                <StepBody>
                  <FlexItem>{verifyNow}</FlexItem>
                </StepBody>
              )}
            </ListItem>
          </List>
        </StackItem>
        <StackItem>
          <CollapsedSection
            toggleText={intl.formatMessage(messages.manualToggle)}
          >
            <Flex direction={{ default: "column" }} gap={{ default: "gapSm" }}>
              <FlexItem>
                <Content component="p">
                  {intl.formatMessage(messages.manualText)}
                </Content>
              </FlexItem>
              <FlexItem>
                <CommandBlock
                  copyAriaLabel={intl.formatMessage(messages.copyFileContent)}
                  copyText={fileContent}
                />
              </FlexItem>
              <FlexItem>
                <OwnersNote />
              </FlexItem>
            </Flex>
          </CollapsedSection>
        </StackItem>
        {reason === "AwaitingProof" ? (
          <StackItem>
            <CollapsedSection
              toggleText={intl.formatMessage(messages.existingFileToggle)}
            >
              <EntryGuidance
                editLink={editLink}
                entry={entry}
                viewLink={viewLink}
              />
            </CollapsedSection>
          </StackItem>
        ) : null}
      </Stack>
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
          <VerifiedFileLinks
            editLink={guidance.verifiedEditLink}
            viewLink={guidance.verifiedViewLink}
          />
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
