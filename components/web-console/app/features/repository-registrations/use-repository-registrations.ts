import { useDebouncedValue } from "@openshift-online/hypershell-gateway-management-ui";
import {
  keepPreviousData,
  type QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";

import {
  defaultRepositoryVerifyWaitSeconds,
  isRepositoryVerificationAnswered,
  repositoryVerificationAnswer,
  type AcceptedRepositoryVerification,
  type RepositoryRegistration,
  type RepositoryRegistrationCreateRequest,
  type RepositoryRegistrationListRequest,
  type RepositoryRegistrationOperations,
  type RepositoryVerificationAnswer,
} from "../../application/repository-registrations/repository-registration-types";
import { repositoryRegistrationOperations } from "../../composition/repository-registration-composition";
import {
  repositoryRegistrationError,
  retryRepositoryRegistrationQuery,
} from "./repository-registration-errors";
import { repositoryRegistrationQueryKeys } from "./repository-registration-query-keys";

/** Search input coalesces for 300 ms (WEB-REPO-03). */
export const repositoryRegistrationSearchDebounceMilliseconds = 300;
/** Detail stale time (WEB-REPO-08). */
export const repositoryRegistrationDetailStaleMilliseconds = 5_000;
/** Refetch interval and limit after an accepted request (WEB-REPO-07). */
export const repositoryVerifyPollMilliseconds = 5_000;
export const repositoryVerifyPollLimitMilliseconds = 60_000;
/** API error codes that Verify now maps to its own message (WEB-REPO-07). */
const registrationClosedCode = "repository_registration_closed";
const verificationUnavailableCode = "repository_verification_unavailable";

/**
 * The application operations the area uses. Defaults to the composition root;
 * tests and Storybook supply fake operations.
 */
export const RepositoryRegistrationOperationsContext =
  createContext<RepositoryRegistrationOperations>(
    repositoryRegistrationOperations,
  );

export function useRepositoryRegistrationOperations() {
  return useContext(RepositoryRegistrationOperationsContext);
}

/**
 * One page of the registration list (WEB-REPO-03, WEB-REPO-08): server-side
 * search, filter, sort, and paging; previous rows stay while the next page
 * loads; superseded requests are cancelled through the abort signal.
 */
export function useRepositoryRegistrationList(
  request: RepositoryRegistrationListRequest,
) {
  const operations = useRepositoryRegistrationOperations();
  const search = useDebouncedValue(
    request.search,
    repositoryRegistrationSearchDebounceMilliseconds,
  );
  const effectiveRequest: RepositoryRegistrationListRequest = {
    ...request,
    search,
  };
  const query = useQuery({
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      operations.listRepositoryRegistrations(effectiveRequest, signal),
    queryKey: repositoryRegistrationQueryKeys.list(effectiveRequest),
    retry: retryRepositoryRegistrationQuery,
  });
  return { query, request: effectiveRequest };
}

interface PollWindow {
  /** The answer, kept once when the refetch first finds it. */
  answer: RepositoryVerificationAnswer | undefined;
  /** True once the 60-second refetch limit has passed. */
  expired: boolean;
  /** The `verification_requested_at` of the `202` response. */
  requestedAt: string | undefined;
  until: number;
}

/**
 * Where the last accepted verification request stands on this page
 * (WEB-REPO-07): `waiting` while the bounded refetch runs, `answered` with
 * the outcome once a refetch finds it, and `unanswered` when the refetch
 * limit passed without one. Undefined before a request.
 */
export type VerificationRequestStatus =
  | { answer: RepositoryVerificationAnswer; status: "answered" }
  | { status: "unanswered" }
  | { status: "waiting" };

/**
 * The registration (WEB-REPO-08): 5-second stale time, refetch on window
 * focus, and the bounded refetch after an accepted verification request. The
 * refetch stops on unmount, after 60 seconds, or when the request is
 * answered: `verification_request_answered_at` is not earlier than the
 * `verification_requested_at` of the `202` response (WEB-REPO-07).
 */
export function useRepositoryRegistration(repositoryId: string) {
  const operations = useRepositoryRegistrationOperations();
  const [poll, setPoll] = useState<PollWindow>();
  const query = useQuery({
    queryFn: ({ signal }) =>
      operations.getRepositoryRegistration(repositoryId, signal),
    queryKey: repositoryRegistrationQueryKeys.detail(repositoryId),
    refetchInterval: (current) => {
      const data = current.state.data;
      return poll !== undefined &&
        !poll.expired &&
        Date.now() < poll.until &&
        (data === undefined ||
          !isRepositoryVerificationAnswered(data, poll.requestedAt))
        ? repositoryVerifyPollMilliseconds
        : false;
    },
    refetchOnWindowFocus: true,
    retry: retryRepositoryRegistrationQuery,
    staleTime: repositoryRegistrationDetailStaleMilliseconds,
  });

  // Keeps the first answer of the request, so that the live region announces
  // it once even when a later refetch changes the registration again.
  const data = query.data;
  if (
    poll !== undefined &&
    poll.answer === undefined &&
    data !== undefined &&
    isRepositoryVerificationAnswered(data, poll.requestedAt)
  ) {
    setPoll({ ...poll, answer: repositoryVerificationAnswer(data) });
  }

  // Ends the refetch window after 60 seconds. It checks once a second, like
  // the Verify now countdown, so both end together.
  const until = poll?.until;
  const expired = poll?.expired ?? false;
  useEffect(() => {
    if (until === undefined || expired) {
      return undefined;
    }
    const timer = window.setInterval(() => {
      if (Date.now() < until) {
        return;
      }
      window.clearInterval(timer);
      setPoll((current) =>
        current?.until === until ? { ...current, expired: true } : current,
      );
    }, 1_000);
    return () => {
      window.clearInterval(timer);
    };
  }, [expired, until]);

  const startPolling = useCallback(
    (accepted: AcceptedRepositoryVerification) => {
      setPoll({
        answer: undefined,
        expired: false,
        requestedAt: accepted.verificationRequestedAt,
        until: Date.now() + repositoryVerifyPollLimitMilliseconds,
      });
    },
    [],
  );

  let request: VerificationRequestStatus | undefined;
  if (poll?.answer !== undefined) {
    request = { answer: poll.answer, status: "answered" };
  } else if (poll?.expired === true) {
    request = { status: "unanswered" };
  } else if (poll !== undefined) {
    request = { status: "waiting" };
  }
  return { query, request, startPolling };
}

/**
 * The delete request (WEB-REPO-08, WEB-REPO-16). It is never retried
 * automatically.
 */
export function useDeleteRepositoryRegistration(repositoryId: string) {
  const operations = useRepositoryRegistrationOperations();
  return useMutation({
    mutationFn: () => operations.deleteRepositoryRegistration(repositoryId),
    retry: false,
  });
}

/** The cache changes of a delete result (WEB-REPO-08). */
export interface RepositoryDeleteCache {
  /**
   * After `204` or `404`: removes the detail query and invalidates the list
   * queries. Call it only when nothing else observes the detail query any
   * more: the delete modal calls it as it unmounts, after the list page closed
   * it, or after the route change away from the detail page unmounted that
   * page and its detail observer.
   */
  forget: (repositoryId: string) => Promise<void>;
  /**
   * After `403`, `409` `repository_in_use`, `503`
   * `repository_delete_incomplete`, or no response: refetches the detail
   * query and, when asked, the list queries.
   */
  refresh: (repositoryId: string, options: { lists: boolean }) => Promise<void>;
}

/**
 * The cache changes of a delete result. The functions keep their identity for
 * one query client, so an effect can depend on them.
 */
export function useRepositoryDeleteCache(): RepositoryDeleteCache {
  const queryClient = useQueryClient();
  return useMemo(() => createRepositoryDeleteCache(queryClient), [queryClient]);
}

function createRepositoryDeleteCache(
  queryClient: QueryClient,
): RepositoryDeleteCache {
  return {
    forget: (repositoryId) => {
      queryClient.removeQueries({
        exact: true,
        queryKey: repositoryRegistrationQueryKeys.detail(repositoryId),
      });
      return queryClient.invalidateQueries({
        queryKey: repositoryRegistrationQueryKeys.lists(),
      });
    },
    refresh: async (repositoryId, options) => {
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: repositoryRegistrationQueryKeys.detail(repositoryId),
        }),
        ...(options.lists
          ? [
              queryClient.invalidateQueries({
                queryKey: repositoryRegistrationQueryKeys.lists(),
              }),
            ]
          : []),
      ]);
    },
  };
}

export type VerifyNowMessage =
  "accepted" | "closed" | "denied" | "failed" | "unavailable";

export interface VerifyNowState {
  /** The last announced change of availability, for the live region. */
  announcement: "available" | "wait-started" | undefined;
  isPending: boolean;
  message: VerifyNowMessage | undefined;
  request: () => void;
  /** Whole seconds until the next check is possible; 0 when available. */
  waitSeconds: number;
  /** Seconds at the start of the current wait. */
  waitStartSeconds: number;
}

/**
 * The Verify now workflow (WEB-REPO-07, WEB-REPO-08). It is never retried
 * automatically. A `202` invalidates the detail and list queries, starts the
 * bounded refetch, and waits 60 seconds; a `429` waits for `Retry-After`.
 */
export function useVerifyNow(
  repository: RepositoryRegistration | undefined,
  onAccepted: (accepted: AcceptedRepositoryVerification) => void,
): VerifyNowState {
  const operations = useRepositoryRegistrationOperations();
  const queryClient = useQueryClient();
  const [message, setMessage] = useState<VerifyNowMessage>();
  const [waitUntil, setWaitUntil] = useState<number>();
  const [waitStartSeconds, setWaitStartSeconds] = useState(0);
  const [now, setNow] = useState(() => Date.now());
  const [announcement, setAnnouncement] =
    useState<VerifyNowState["announcement"]>();
  const repositoryId = repository?.id ?? "";

  const startWait = (seconds: number) => {
    const start = Date.now();
    setNow(start);
    setWaitStartSeconds(seconds);
    setWaitUntil(start + seconds * 1000);
    setAnnouncement("wait-started");
  };

  const mutation = useMutation({
    mutationFn: () => operations.requestRepositoryVerification(repositoryId),
    onError: (error) => {
      const typed = repositoryRegistrationError(error);
      switch (typed?.kind) {
        case "rate-limited":
          setMessage(undefined);
          startWait(
            typed.retryAfterSeconds ?? defaultRepositoryVerifyWaitSeconds,
          );
          return;
        case "conflicted":
          if (typed.code !== registrationClosedCode) {
            // Any other conflict: the button is available again for a retry.
            setMessage("failed");
            return;
          }
          setMessage("closed");
          break;
        case "unavailable":
          if (
            typed.statusCode !== 503 ||
            typed.code !== verificationUnavailableCode
          ) {
            // Any other failure, such as a 503 from the BFF session store or
            // a router: the button is available again for a retry.
            setMessage("failed");
            return;
          }
          setMessage("unavailable");
          break;
        case "denied":
          setMessage("denied");
          return;
        default:
          setMessage("failed");
          return;
      }
      void queryClient.invalidateQueries({
        queryKey: repositoryRegistrationQueryKeys.detail(repositoryId),
      });
    },
    onSuccess: (accepted) => {
      setMessage("accepted");
      startWait(defaultRepositoryVerifyWaitSeconds);
      onAccepted(accepted);
      void queryClient.invalidateQueries({
        queryKey: repositoryRegistrationQueryKeys.detail(repositoryId),
      });
      void queryClient.invalidateQueries({
        queryKey: repositoryRegistrationQueryKeys.lists(),
      });
    },
    retry: false,
  });

  // Counts down in whole seconds; the live region announces only the start
  // and the end of the wait, never each second (WEB-REPO-07).
  useEffect(() => {
    if (waitUntil === undefined) {
      return undefined;
    }
    const timer = window.setInterval(() => {
      const current = Date.now();
      setNow(current);
      if (current >= waitUntil) {
        window.clearInterval(timer);
        setWaitUntil(undefined);
        setAnnouncement("available");
      }
    }, 1_000);
    return () => {
      window.clearInterval(timer);
    };
  }, [waitUntil]);

  const waitSeconds =
    waitUntil === undefined
      ? 0
      : Math.max(0, Math.ceil((waitUntil - now) / 1000));

  return {
    announcement,
    isPending: mutation.isPending,
    message,
    request: () => {
      if (mutation.isPending || waitSeconds > 0 || repositoryId === "") {
        return;
      }
      setMessage(undefined);
      mutation.mutate();
    },
    waitSeconds,
    waitStartSeconds,
  };
}

/**
 * The register request (WEB-REPO-12, WEB-REPO-13). It is never retried
 * automatically. A `201` puts the created registration in the detail query,
 * so that its detail page shows it at once, and refreshes the lists.
 */
export function useRegisterRepository() {
  const operations = useRepositoryRegistrationOperations();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: RepositoryRegistrationCreateRequest) =>
      operations.registerRepository(request),
    onSuccess: (repository) => {
      queryClient.setQueryData(
        repositoryRegistrationQueryKeys.detail(repository.id),
        repository,
      );
      void queryClient.invalidateQueries({
        queryKey: repositoryRegistrationQueryKeys.lists(),
      });
    },
    retry: false,
  });
}

/** Refreshes the registration lists, for example after an unknown outcome. */
export function useInvalidateRepositoryRegistrationLists() {
  const queryClient = useQueryClient();
  return useCallback(
    () =>
      queryClient.invalidateQueries({
        queryKey: repositoryRegistrationQueryKeys.lists(),
      }),
    [queryClient],
  );
}
