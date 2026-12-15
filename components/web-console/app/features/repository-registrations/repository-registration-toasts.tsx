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

import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";

export interface RepositoryRegistrationToast {
  body?: string;
  title: string;
  variant: "info" | "success";
}

interface ToastEntry extends RepositoryRegistrationToast {
  key: number;
}

type PushToast = (toast: RepositoryRegistrationToast) => void;

const ToastContext = createContext<PushToast>(() => undefined);

/**
 * Toasts for the area (WEB-REPO-16): a live region that closes manually or
 * times out and never takes focus. Toast text names a registration; it never
 * carries an API reason.
 */
export function RepositoryRegistrationToastProvider({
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
export function useRepositoryRegistrationToasts(): PushToast {
  return useContext(ToastContext);
}

/**
 * Navigation state that carries a toast to the collection page after a delete
 * from the detail page (WEB-REPO-16, WEB-PSA-15).
 */
export interface RepositoryRegistrationToastNavigationState {
  repositoryRegistrationToast?: RepositoryRegistrationToast;
}

/** Reads a toast from navigation state, if one is present and well formed. */
export function repositoryToastFromNavigationState(
  state: unknown,
): RepositoryRegistrationToast | undefined {
  if (typeof state !== "object" || state === null) {
    return undefined;
  }
  const navigationState = state as RepositoryRegistrationToastNavigationState;
  const candidate = navigationState.repositoryRegistrationToast;
  if (
    candidate === undefined ||
    typeof candidate.title !== "string" ||
    !["info", "success"].includes(candidate.variant)
  ) {
    return undefined;
  }
  return candidate;
}
