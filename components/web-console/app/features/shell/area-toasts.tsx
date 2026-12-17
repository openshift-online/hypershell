import {
  Alert,
  AlertActionCloseButton,
  AlertGroup,
} from "@patternfly/react-core";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { useLocation, useNavigate } from "react-router";

/*
 * The toasts of a console area (patterns/operation-result.md): one live toast
 * alert group per area that closes manually or times out and never takes
 * focus, and the hand-over of a toast to the next page in navigation state.
 * Each area names the group and the close button and owns its toast type
 * and navigation state key. Toast text is rendered only as React text.
 */

export type AreaToastVariant = "danger" | "info" | "success";

export interface AreaToast {
  body?: string;
  title: string;
  variant: AreaToastVariant;
}

type PushAreaToast = (toast: AreaToast) => void;

interface ToastEntry extends AreaToast {
  key: number;
}

const AreaToastContext = createContext<PushAreaToast>(() => undefined);

/** How long a toast stays before it closes by itself. */
const areaToastTimeoutMilliseconds = 8000;

/** The toast alert group of an area and the context that pushes to it. */
export function AreaToastProvider({
  children,
  closeLabel,
  groupLabel,
}: Readonly<{
  children: React.ReactNode;
  /** The accessible name of the close button of each toast. */
  closeLabel: string;
  /** The accessible name of the toast alert group. */
  groupLabel: string;
}>) {
  const [toasts, setToasts] = useState<readonly ToastEntry[]>([]);
  const nextKey = useRef(1);
  const push = useCallback<PushAreaToast>((toast) => {
    const key = nextKey.current;
    nextKey.current += 1;
    setToasts((current) => [...current, { ...toast, key }]);
  }, []);
  const dismiss = (key: number) => {
    setToasts((current) => current.filter((toast) => toast.key !== key));
  };
  return (
    <AreaToastContext.Provider value={push}>
      {children}
      <AlertGroup aria-label={groupLabel} isLiveRegion isToast>
        {toasts.map((toast) => (
          <Alert
            actionClose={
              <AlertActionCloseButton
                aria-label={closeLabel}
                onClose={() => {
                  dismiss(toast.key);
                }}
              />
            }
            key={toast.key}
            onTimeout={() => {
              dismiss(toast.key);
            }}
            timeout={areaToastTimeoutMilliseconds}
            title={toast.title}
            variant={toast.variant}
          >
            {toast.body}
          </Alert>
        ))}
      </AlertGroup>
    </AreaToastContext.Provider>
  );
}

/** Returns the function that shows a toast in the nearest area provider. */
export function useAreaToasts(): PushAreaToast {
  return useContext(AreaToastContext);
}

/**
 * Reads the toast under `key` of navigation state, when it is present and
 * well formed and its variant is one of `variants`.
 */
export function areaToastFromNavigationState<T extends AreaToast>(
  state: unknown,
  key: string,
  variants: readonly T["variant"][],
): T | undefined {
  if (typeof state !== "object" || state === null) {
    return undefined;
  }
  const candidate: unknown = (state as Record<string, unknown>)[key];
  if (typeof candidate !== "object" || candidate === null) {
    return undefined;
  }
  const { body, title, variant } = candidate as Record<string, unknown>;
  if (
    typeof title !== "string" ||
    (body !== undefined && typeof body !== "string") ||
    !(variants as readonly unknown[]).includes(variant)
  ) {
    return undefined;
  }
  return candidate as T;
}

/**
 * Shows the toast that a page handed over in navigation state, read with
 * `read`, then clears that state so that a refresh or Back does not show it
 * again (patterns/operation-result.md). `read` must keep its identity, for
 * example a module-level function.
 */
export function AreaNavigationToast({
  read,
}: Readonly<{ read: (state: unknown) => AreaToast | undefined }>) {
  const location = useLocation();
  const navigate = useNavigate();
  const pushToast = useAreaToasts();
  const toast = read(location.state);
  useEffect(() => {
    if (toast) {
      pushToast(toast);
      void navigate(
        { hash: location.hash, search: location.search },
        { replace: true, state: null },
      );
    }
  }, [location.hash, location.search, navigate, pushToast, toast]);
  return null;
}
