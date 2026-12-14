import {
  Alert,
  AlertActionCloseButton,
  AlertGroup,
} from "@patternfly/react-core";
import {
  createContext,
  useCallback,
  useContext,
  useRef,
  useState,
} from "react";
import { useIntl } from "react-intl";

import { platformServiceAccountsMessages as messages } from "./platform-service-accounts-messages";

export interface PlatformServiceAccountToast {
  body?: string;
  title: string;
  variant: "danger" | "info" | "success";
}

interface ToastEntry extends PlatformServiceAccountToast {
  key: number;
}

type PushToast = (toast: PlatformServiceAccountToast) => void;

const ToastContext = createContext<PushToast>(() => undefined);

/**
 * Toasts for the area (WEB-PSA-23): a live region that never takes focus.
 * Toast text names an account or a person; it never carries a secret.
 */
export function PlatformServiceAccountToastProvider({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const intl = useIntl();
  const [toasts, setToasts] = useState<readonly ToastEntry[]>([]);
  const nextKey = useRef(1);
  const push = useCallback<PushToast>((toast) => {
    const key = nextKey.current;
    nextKey.current += 1;
    setToasts((current) => [...current, { ...toast, key }]);
  }, []);
  const dismiss = (key: number) => {
    setToasts((current) => current.filter((toast) => toast.key !== key));
  };
  return (
    <ToastContext.Provider value={push}>
      {children}
      <AlertGroup
        aria-label={intl.formatMessage(messages.notifications)}
        isLiveRegion
        isToast
      >
        {toasts.map((toast) => (
          <Alert
            actionClose={
              <AlertActionCloseButton
                aria-label={intl.formatMessage(messages.closeNotification)}
                onClose={() => {
                  dismiss(toast.key);
                }}
              />
            }
            key={toast.key}
            onTimeout={() => {
              dismiss(toast.key);
            }}
            timeout={8000}
            title={toast.title}
            variant={toast.variant}
          >
            {toast.body}
          </Alert>
        ))}
      </AlertGroup>
    </ToastContext.Provider>
  );
}

/** Returns the function that shows a toast in the nearest provider. */
export function usePlatformServiceAccountToasts(): PushToast {
  return useContext(ToastContext);
}

/**
 * Navigation state that carries a toast to the next page, for example the
 * collection page after a delete from the detail page (WEB-PSA-15).
 */
export interface PlatformServiceAccountToastNavigationState {
  platformServiceAccountToast?: PlatformServiceAccountToast;
}

/** Reads a toast from navigation state, if one is present and well formed. */
export function toastFromNavigationState(
  state: unknown,
): PlatformServiceAccountToast | undefined {
  if (typeof state !== "object" || state === null) {
    return undefined;
  }
  const navigationState = state as PlatformServiceAccountToastNavigationState;
  const candidate = navigationState.platformServiceAccountToast;
  if (
    candidate === undefined ||
    typeof candidate.title !== "string" ||
    !["danger", "info", "success"].includes(candidate.variant)
  ) {
    return undefined;
  }
  return candidate;
}
