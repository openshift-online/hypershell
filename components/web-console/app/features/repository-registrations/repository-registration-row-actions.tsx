import {
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
  type MenuToggleElement,
} from "@patternfly/react-core";
import { EllipsisVIcon } from "@patternfly/react-icons";
import { useRef, useState } from "react";
import { useIntl } from "react-intl";

import type { RepositoryRegistration } from "../../application/repository-registrations/repository-registration-types";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";

/**
 * The row action menu of a registration (WEB-REPO-09): Delete, shown only to
 * a caller who may delete (WEB-REPO-14).
 */
export function RepositoryRegistrationRowActions({
  name,
  onRequest,
  repository,
}: {
  /** The display name of the row, used in the accessible menu name. */
  name: string;
  /**
   * Opens the delete confirmation. The opener is this row's menu toggle,
   * which gets focus back when the confirmation closes (WEB-REPO-10).
   */
  onRequest: (
    repository: RepositoryRegistration,
    opener: HTMLElement | null,
  ) => void;
  repository: RepositoryRegistration;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const toggleElementRef = useRef<MenuToggleElement | null>(null);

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
          aria-label={intl.formatMessage(messages.deleteRowActions, { name })}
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
          isDanger
          onClick={() => {
            onRequest(repository, toggleElementRef.current);
          }}
        >
          {intl.formatMessage(messages.deleteAction)}
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}
