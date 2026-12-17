import { useIntl } from "react-intl";

import {
  AreaNavigationToast,
  AreaToastProvider,
  areaToastFromNavigationState,
  useAreaToasts,
} from "../shell/area-toasts";
import { platformServiceAccountsMessages as messages } from "./platform-service-accounts-messages";

export interface PlatformServiceAccountToast {
  body?: string;
  title: string;
  variant: "danger" | "info" | "success";
}

type PushToast = (toast: PlatformServiceAccountToast) => void;

/**
 * Toasts for the area (WEB-PSA-23): the shared area toast group, a live
 * region that never takes focus. Toast text names an account or a person; it
 * never carries a secret.
 */
export function PlatformServiceAccountToastProvider({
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
export function usePlatformServiceAccountToasts(): PushToast {
  return useAreaToasts();
}

/**
 * Navigation state that carries a toast to the next page, for example the
 * collection page after a delete from the detail page (WEB-PSA-15).
 */
export interface PlatformServiceAccountToastNavigationState {
  platformServiceAccountToast?: PlatformServiceAccountToast;
}

const navigationStateKey: keyof PlatformServiceAccountToastNavigationState =
  "platformServiceAccountToast";

/** Reads a toast from navigation state, if one is present and well formed. */
export function toastFromNavigationState(
  state: unknown,
): PlatformServiceAccountToast | undefined {
  return areaToastFromNavigationState<PlatformServiceAccountToast>(
    state,
    navigationStateKey,
    ["danger", "info", "success"],
  );
}

/**
 * Shows a toast handed over in navigation state, then clears the state so a
 * refresh or Back does not show it again (WEB-PSA-15).
 */
export function PlatformServiceAccountNavigationToast() {
  return <AreaNavigationToast read={toastFromNavigationState} />;
}
