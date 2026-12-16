import { ResourceRefreshButton } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Content,
  Dropdown,
  DropdownItem,
  DropdownList,
  Flex,
  FlexItem,
  HelperText,
  HelperTextItem,
  MenuToggle,
  Spinner,
  Stack,
  StackItem,
  Title,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
} from "@patternfly/react-core";
import { EllipsisVIcon } from "@patternfly/react-icons";
import {
  Table,
  Tbody,
  Td,
  Th,
  Thead,
  Tr,
  type ThProps,
} from "@patternfly/react-table";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import {
  isRepositoryManagedPlatformServiceAccount,
  platformServiceAccountOwnerLimit,
  type PlatformServiceAccount,
  type PlatformServiceAccountOwner,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  AddPlatformServiceAccountOwnerDialog,
  platformServiceAccountPersonName,
  RemovePlatformServiceAccountOwnerDialog,
} from "./platform-service-account-owner-dialogs";
import { platformServiceAccountOwnerMessages as messages } from "./platform-service-account-owner-messages";
import { PlatformServiceAccountSourceFile } from "./platform-service-account-source-file";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import { usePlatformServiceAccountOwners } from "./use-platform-service-account-detail";

type OwnerSortField = "added" | "name" | "userId";

const sortFields: readonly OwnerSortField[] = ["name", "userId", "added"];

function compareOwners(
  left: PlatformServiceAccountOwner,
  right: PlatformServiceAccountOwner,
  field: OwnerSortField,
): number {
  switch (field) {
    case "added":
      return Date.parse(left.createdAt) - Date.parse(right.createdAt);
    case "userId":
      return left.username.localeCompare(right.username);
    case "name":
      return platformServiceAccountPersonName(left).localeCompare(
        platformServiceAccountPersonName(right),
      );
  }
}

/** Sorts the bounded owners list in the browser (WEB-PSA-18). */
export function sortPlatformServiceAccountOwners(
  owners: readonly PlatformServiceAccountOwner[],
  field: OwnerSortField,
  direction: "asc" | "desc",
): PlatformServiceAccountOwner[] {
  const sign = direction === "asc" ? 1 : -1;
  return [...owners].sort(
    (left, right) => sign * compareOwners(left, right, field),
  );
}

function OwnerRowActions({
  isLastOwner,
  isRepositoryManaged,
  onRemove,
  owner,
}: {
  isLastOwner: boolean;
  /** Owners come from the repository declaration (WEB-PSA-25). */
  isRepositoryManaged: boolean;
  onRemove: () => void;
  owner: PlatformServiceAccountOwner;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  return (
    <Dropdown
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={() => {
        setIsOpen(false);
      }}
      popperProps={{ position: "right" }}
      shouldFocusToggleOnSelect
      toggle={(toggleRef) => (
        <MenuToggle
          aria-label={intl.formatMessage(messages.rowActions, {
            ownerName: platformServiceAccountPersonName(owner),
          })}
          isExpanded={isOpen}
          onClick={() => {
            setIsOpen((open) => !open);
          }}
          ref={toggleRef}
          variant="plain"
        >
          <EllipsisVIcon aria-hidden />
        </MenuToggle>
      )}
    >
      <DropdownList>
        <DropdownItem
          description={
            isRepositoryManaged
              ? intl.formatMessage(sharedMessages.repositoryOwnersReason)
              : isLastOwner
                ? intl.formatMessage(messages.lastOwnerReason)
                : undefined
          }
          isAriaDisabled={isLastOwner || isRepositoryManaged}
          onClick={onRemove}
        >
          {intl.formatMessage(messages.removeOwner)}
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}

/** The Owners tab (WEB-PSA-18): bounded list, no paging, browser sort. */
export function PlatformServiceAccountOwnersTab({
  account,
  collectionHref,
  currentUser,
}: {
  account: PlatformServiceAccount;
  collectionHref: string;
  currentUser: { isPlatformAdmin: boolean; username?: string };
}) {
  const intl = useIntl();
  const limitReasonId = useId();
  const repositoryManaged = isRepositoryManagedPlatformServiceAccount(account);
  const owners = usePlatformServiceAccountOwners(account.id, true);
  const [sortField, setSortField] = useState<OwnerSortField>("name");
  const [sortDirection, setSortDirection] = useState<"asc" | "desc">("asc");
  const [isAddOpen, setIsAddOpen] = useState(false);
  const [removing, setRemoving] = useState<PlatformServiceAccountOwner>();

  const isOwn = (owner: PlatformServiceAccountOwner) =>
    currentUser.username !== undefined &&
    owner.username === currentUser.username;

  const sortParams = (field: OwnerSortField): ThProps["sort"] => ({
    columnIndex: sortFields.indexOf(field),
    onSort: (_event, _index, direction) => {
      setSortField(field);
      setSortDirection(direction);
    },
    sortBy: {
      direction: sortDirection,
      index: sortFields.indexOf(sortField),
    },
  });

  const header = (
    <StackItem>
      <Flex
        alignItems={{ default: "alignItemsFlexStart" }}
        flexWrap={{ default: "nowrap" }}
        justifyContent={{ default: "justifyContentSpaceBetween" }}
      >
        <FlexItem>
          <Title headingLevel="h2" size="lg">
            {intl.formatMessage(messages.title)}
          </Title>
          <Content component="p">
            {intl.formatMessage(
              repositoryManaged
                ? messages.repositoryDescription
                : messages.description,
            )}
          </Content>
          {repositoryManaged ? (
            <PlatformServiceAccountSourceFile account={account} />
          ) : null}
        </FlexItem>
        <FlexItem>
          <ResourceRefreshButton
            ariaLabel={intl.formatMessage(messages.refresh)}
            isRefreshing={owners.isFetching && !owners.isPending}
            onRefresh={() => owners.refetch()}
          />
        </FlexItem>
      </Flex>
    </StackItem>
  );

  if (owners.isPending) {
    return (
      <Stack hasGutter>
        {header}
        <StackItem>
          <Spinner aria-label={intl.formatMessage(messages.loading)} />
        </StackItem>
      </Stack>
    );
  }
  if (owners.isError) {
    return (
      <Stack hasGutter>
        {header}
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void owners.refetch()}>
                {intl.formatMessage(messages.retry)}
              </AlertActionLink>
            }
            isInline
            title={intl.formatMessage(messages.loadError)}
            variant="danger"
          />
        </StackItem>
      </Stack>
    );
  }

  const rows = sortPlatformServiceAccountOwners(
    owners.data,
    sortField,
    sortDirection,
  );
  // The repository declaration owns the owners of a repository-managed
  // account, so it has no last owner alert (WEB-PSA-18).
  const hasOneOwner = owners.data.length === 1 && !repositoryManaged;
  const onlyOwner = hasOneOwner ? owners.data[0] : undefined;
  const atLimit = owners.data.length >= platformServiceAccountOwnerLimit;
  // A repository-managed account takes its owners from the repository
  // declaration, so Add owner is disabled with that reason (WEB-PSA-25).
  const addDisabled = repositoryManaged || atLimit;

  return (
    <Stack hasGutter>
      {header}
      {onlyOwner ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.lastOwnerAlertTitle, {
              ownerName: platformServiceAccountPersonName(onlyOwner),
            })}
            variant="info"
          >
            {intl.formatMessage(messages.lastOwnerAlertBody)}
          </Alert>
        </StackItem>
      ) : null}
      <StackItem>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem>
              <Button
                aria-describedby={addDisabled ? limitReasonId : undefined}
                isAriaDisabled={addDisabled}
                onClick={() => {
                  setIsAddOpen(true);
                }}
                variant="primary"
              >
                {intl.formatMessage(messages.addOwner)}
              </Button>
            </ToolbarItem>
            {addDisabled ? (
              <ToolbarItem>
                <HelperText id={limitReasonId}>
                  <HelperTextItem>
                    {repositoryManaged
                      ? intl.formatMessage(
                          sharedMessages.repositoryOwnersReason,
                        )
                      : intl.formatMessage(messages.ownerLimitReason, {
                          limit: platformServiceAccountOwnerLimit,
                        })}
                  </HelperTextItem>
                </HelperText>
              </ToolbarItem>
            ) : null}
          </ToolbarContent>
        </Toolbar>
        <Table
          aria-label={intl.formatMessage(messages.tableLabel, {
            accountName: account.name,
          })}
          variant="compact"
        >
          <Thead>
            <Tr>
              <Th sort={sortParams("name")}>
                {intl.formatMessage(messages.columnName)}
              </Th>
              <Th sort={sortParams("userId")}>
                {intl.formatMessage(messages.columnUserId)}
              </Th>
              <Th sort={sortParams("added")}>
                {intl.formatMessage(messages.columnAdded)}
              </Th>
              <Th
                screenReaderText={intl.formatMessage(messages.columnActions)}
              />
            </Tr>
          </Thead>
          <Tbody>
            {rows.map((owner) => {
              const name = platformServiceAccountPersonName(owner);
              return (
                <Tr key={owner.userId}>
                  <Td dataLabel={intl.formatMessage(messages.columnName)}>
                    {isOwn(owner)
                      ? intl.formatMessage(messages.ownMarker, {
                          ownerName: name,
                        })
                      : name}
                  </Td>
                  <Td dataLabel={intl.formatMessage(messages.columnUserId)}>
                    {owner.username}
                  </Td>
                  <Td dataLabel={intl.formatMessage(messages.columnAdded)}>
                    {Number.isNaN(Date.parse(owner.createdAt))
                      ? null
                      : intl.formatDate(owner.createdAt, {
                          dateStyle: "medium",
                        })}
                  </Td>
                  <Td isActionCell modifier="fitContent">
                    <OwnerRowActions
                      isLastOwner={owners.data.length <= 1}
                      isRepositoryManaged={repositoryManaged}
                      onRemove={() => {
                        setRemoving(owner);
                      }}
                      owner={owner}
                    />
                  </Td>
                </Tr>
              );
            })}
          </Tbody>
        </Table>
      </StackItem>
      {isAddOpen ? (
        <AddPlatformServiceAccountOwnerDialog
          account={account}
          onClose={() => {
            setIsAddOpen(false);
          }}
        />
      ) : null}
      {removing ? (
        <RemovePlatformServiceAccountOwnerDialog
          account={account}
          collectionHref={collectionHref}
          isPlatformAdmin={currentUser.isPlatformAdmin}
          isSelf={isOwn(removing)}
          onClose={() => {
            setRemoving(undefined);
          }}
          owner={removing}
        />
      ) : null}
    </Stack>
  );
}
