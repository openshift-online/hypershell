import { useIntl } from "react-intl";

import {
  AreaNavigationToast,
  AreaToastProvider,
  areaToastFromNavigationState,
  useAreaToasts,
} from "../shell/area-toasts";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";

export interface RepositoryRegistrationToast {
  body?: string;
  title: string;
  variant: "info" | "success";
}

type PushToast = (toast: RepositoryRegistrationToast) => void;

/**
 * Toasts for the area (WEB-REPO-16): the shared area toast group, a live
 * region that closes manually or times out and never takes focus. Toast text
 * names a registration; it never carries an API reason.
 */
export function RepositoryRegistrationToastProvider({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const intl = useIntl();
  return (
    <AreaToastProvider
      closeLabel={intl.formatMessage(messages.closeNotification)}
      groupLabel={intl.formatMessage(messages.notifications)}
    >
      {children}
    </AreaToastProvider>
  );
}

/** Returns the function that shows a toast in the nearest provider. */
export function useRepositoryRegistrationToasts(): PushToast {
  return useAreaToasts();
}

/**
 * Navigation state that carries a toast to the collection page after a delete
 * from the detail page (WEB-REPO-16, WEB-PSA-15).
 */
export interface RepositoryRegistrationToastNavigationState {
  repositoryRegistrationToast?: RepositoryRegistrationToast;
}

const navigationStateKey: keyof RepositoryRegistrationToastNavigationState =
  "repositoryRegistrationToast";

/** Reads a toast from navigation state, if one is present and well formed. */
export function repositoryToastFromNavigationState(
  state: unknown,
): RepositoryRegistrationToast | undefined {
  return areaToastFromNavigationState<RepositoryRegistrationToast>(
    state,
    navigationStateKey,
    ["info", "success"],
  );
}

/**
 * Shows a toast handed over in navigation state after a delete on the detail
 * page (WEB-REPO-16), then clears the state so a refresh or Back does not
 * show it again.
 */
export function RepositoryRegistrationNavigationToast() {
  return <AreaNavigationToast read={repositoryToastFromNavigationState} />;
}
