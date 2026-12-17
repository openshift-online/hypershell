import {
  Divider,
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
  type MenuToggleElement,
} from "@patternfly/react-core";
import { EllipsisVIcon } from "@patternfly/react-icons";
import { useRef, useState } from "react";
import { useIntl } from "react-intl";
import { useNavigate } from "react-router";

import type { PlatformServiceAccount } from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountActionAvailability } from "./platform-service-account-actions";
import type { PlatformServiceAccountDialogRequest } from "./platform-service-account-dialogs";
import { platformServiceAccountListMessages as messages } from "./platform-service-accounts-list-messages";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";

/** Row action menu with the actions of WEB-PSA-08, Delete last. */
export function PlatformServiceAccountRowActions({
  account,
  detailHref,
  onEnable,
  onRequest,
}: {
  account: PlatformServiceAccount;
  detailHref: (id: string) => string;
  onEnable: (account: PlatformServiceAccount) => void;
  /**
   * Opens a dialog. The opener is this row's menu toggle, which keeps focus
   * when the dialog closes (WEB-PSA-23).
   */
  onRequest: (
    request: PlatformServiceAccountDialogRequest,
    opener: HTMLElement | null,
  ) => void;
}) {
  const intl = useIntl();
  const navigate = useNavigate();
  const [isOpen, setIsOpen] = useState(false);
  const toggleElementRef = useRef<MenuToggleElement | null>(null);
  const request = (dialogRequest: PlatformServiceAccountDialogRequest) => {
    onRequest(dialogRequest, toggleElementRef.current);
  };
  const availability = platformServiceAccountActionAvailability(account);
  const unavailableReason = intl.formatMessage(
    account.status === "provisioning"
      ? messages.availableAfterProvisioning
      : messages.unavailableInStatus,
  );
  const reasonUnless = (available: boolean) =>
    available ? undefined : unavailableReason;
  // A repository-managed account explains Edit, Delete, and Regenerate secret
  // by its origin, not by its status (WEB-PSA-25).
  const repositoryReason = (
    available: boolean,
    reason: typeof sharedMessages.repositoryManagedReason,
  ) =>
    availability.repositoryManaged
      ? intl.formatMessage(reason)
      : reasonUnless(available);
  const toggleDescription = !availability.canToggle
    ? unavailableReason
    : availability.enableCancelsPendingDisable
      ? intl.formatMessage(messages.enableCancelsPendingDisable)
      : undefined;

  return (
    <Dropdown
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={() => {
        setIsOpen(false);
      }}
      popperProps={{ position: "right" }}
      shouldFocusToggleOnSelect
      toggle={(toggleRef: React.RefObject<MenuToggleElement | null>) => (
        <MenuToggle
          aria-label={intl.formatMessage(messages.rowActions, {
            name: account.name,
          })}
          isExpanded={isOpen}
          onClick={() => {
            setIsOpen((open) => !open);
          }}
          ref={(element: MenuToggleElement | null) => {
            toggleElementRef.current = element;
            toggleRef.current = element;
          }}
          variant="plain"
        >
          <EllipsisVIcon aria-hidden />
        </MenuToggle>
      )}
    >
      <DropdownList>
        <DropdownItem
          description={repositoryReason(
            availability.canEdit,
            sharedMessages.repositoryManagedReason,
          )}
          isAriaDisabled={!availability.canEdit}
          onClick={() => {
            request({ account, kind: "edit" });
          }}
        >
          {intl.formatMessage(messages.actionEdit)}
        </DropdownItem>
        <DropdownItem
          onClick={() => {
            void navigate(`${detailHref(account.id)}?tab=owners`);
          }}
        >
          {intl.formatMessage(messages.actionManageOwners)}
        </DropdownItem>
        <DropdownItem
          description={repositoryReason(
            availability.canRegenerate,
            sharedMessages.repositoryNoSecretReason,
          )}
          isAriaDisabled={!availability.canRegenerate}
          onClick={() => {
            request({ account, kind: "regenerate" });
          }}
        >
          {intl.formatMessage(messages.actionRegenerate)}
        </DropdownItem>
        <DropdownItem
          description={toggleDescription}
          isAriaDisabled={!availability.canToggle}
          onClick={() => {
            if (availability.toggleAction === "enable") {
              onEnable(account);
            } else {
              request({ account, kind: "disable" });
            }
          }}
        >
          {intl.formatMessage(
            availability.toggleAction === "enable"
              ? messages.actionEnable
              : messages.actionDisable,
          )}
        </DropdownItem>
        <Divider component="li" />
        <DropdownItem
          description={repositoryReason(
            availability.canDelete,
            sharedMessages.repositoryManagedReason,
          )}
          isAriaDisabled={!availability.canDelete}
          isDanger
          onClick={() => {
            request({ account, kind: "delete" });
          }}
        >
          {intl.formatMessage(messages.actionDelete)}
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}
