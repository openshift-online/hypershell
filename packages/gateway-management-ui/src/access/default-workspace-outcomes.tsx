import {
  Alert,
  AlertActionCloseButton,
  AlertGroup,
} from "@patternfly/react-core";
import { useCallback, useState } from "react";
import { useIntl } from "react-intl";

import { messages } from "../messages";
import { failedReason } from "./default-workspace-status";
import {
  dismissDefaultWorkspaceOutcome,
  emptyDefaultWorkspaceObservation,
  holdDefaultWorkspaceRow,
  observeDefaultWorkspaceRead,
  releaseDefaultWorkspaceRow,
  type DefaultWorkspaceHandoff,
  type DefaultWorkspaceObservation,
  type DefaultWorkspaceOutcome,
  type DefaultWorkspaceRow,
} from "./default-workspace-observation";

/** How long a `success` membership toast stays (WEB-ACC-05, WEB-GLIS-18). */
export const defaultWorkspaceReadyToastMilliseconds = 3_000;
/** How long a `danger` membership toast stays (WEB-ACC-05, WEB-GLIS-18). */
export const defaultWorkspaceFailedToastMilliseconds = 5_000;

/** The parts of a TanStack list query that tell an observed read apart. */
export interface DefaultWorkspaceListQuery<Row> {
  data: { items: readonly Row[] } | undefined;
  dataUpdatedAt: number;
  isFetchedAfterMount: boolean;
  isPlaceholderData: boolean;
}

interface TabObservation {
  isActive: boolean;
  observation: DefaultWorkspaceObservation;
  /** The `dataUpdatedAt` of the last read that was observed or skipped. */
  processedUpdatedAt: number;
}

export interface DefaultWorkspaceOutcomes {
  dismiss: (id: number) => void;
  /** Holds back the toast of a dialog's subject while the dialog is open. */
  hold: (key: string) => void;
  outcomes: readonly DefaultWorkspaceOutcome[];
  /** Releases the dialog's subject with the state the dialog last showed. */
  release: (handoff: DefaultWorkspaceHandoff | undefined) => void;
}

/**
 * Follows the default-workspace memberships of a table and returns one
 * outcome for each change from `pending` to `ready` or `failed` that the tab
 * observed (WEB-ACC-05 observation rules, WEB-GLIS-18).
 *
 * A read is observed when the tab is active and the list query fetched it
 * after the tab mounted or changed its request. Cached data that the tab
 * shows first, and placeholder data from the previous request, are not
 * observations. A tab that becomes active or inactive forgets what it
 * observed and removes its toasts, so a return never replays an outcome.
 */
export function useDefaultWorkspaceOutcomes<Row>({
  isActive,
  query,
  toRow,
}: {
  isActive: boolean;
  query: DefaultWorkspaceListQuery<Row>;
  toRow: (row: Row) => DefaultWorkspaceRow;
}): DefaultWorkspaceOutcomes {
  const [state, setState] = useState<TabObservation>(() => ({
    isActive,
    observation: emptyDefaultWorkspaceObservation,
    processedUpdatedAt: query.dataUpdatedAt,
  }));
  // Adjust the observation during render, the React-recommended alternative
  // to a setState-in-effect. Each step records what it processed, so the
  // next render does not repeat it and the update does not loop.
  let next = state;
  if (isActive !== next.isActive) {
    next = {
      isActive,
      observation: {
        ...emptyDefaultWorkspaceObservation,
        // Toast IDs stay unique across visits.
        nextId: next.observation.nextId,
      },
      processedUpdatedAt: query.dataUpdatedAt,
    };
  }
  if (
    isActive &&
    query.data !== undefined &&
    !query.isPlaceholderData &&
    query.isFetchedAfterMount &&
    query.dataUpdatedAt !== next.processedUpdatedAt
  ) {
    next = {
      ...next,
      observation: observeDefaultWorkspaceRead(
        next.observation,
        query.data.items.map(toRow),
      ),
      processedUpdatedAt: query.dataUpdatedAt,
    };
  }
  if (next !== state) {
    setState(next);
  }

  const dismiss = useCallback((id: number) => {
    setState((previous) => ({
      ...previous,
      observation: dismissDefaultWorkspaceOutcome(previous.observation, id),
    }));
  }, []);
  const hold = useCallback((key: string) => {
    setState((previous) => ({
      ...previous,
      observation: holdDefaultWorkspaceRow(previous.observation, key),
    }));
  }, []);
  const release = useCallback(
    (handoff: DefaultWorkspaceHandoff | undefined) => {
      setState((previous) => ({
        ...previous,
        observation: releaseDefaultWorkspaceRow(previous.observation, handoff),
      }));
    },
    [],
  );
  return { dismiss, hold, outcomes: next.observation.outcomes, release };
}

/**
 * The screen-level toasts for observed default-workspace outcomes
 * (WEB-ACC-05, WEB-GLIS-18; `operation-result` pattern, Asynchronous
 * completion). PatternFly places the toast group in the upper-right corner of
 * the viewport and pauses a timeout while the pointer or focus is on a toast.
 * Focus never moves to a toast.
 */
export function DefaultWorkspaceToasts({
  onDismiss,
  outcomes,
}: {
  onDismiss: (id: number) => void;
  outcomes: readonly DefaultWorkspaceOutcome[];
}) {
  const intl = useIntl();
  return (
    <AlertGroup
      aria-label={intl.formatMessage(messages.notifications)}
      isLiveRegion
      isToast
    >
      {outcomes.map(({ id, name, state }) => {
        const dismiss = () => {
          onDismiss(id);
        };
        const actionClose = (
          <AlertActionCloseButton
            aria-label={intl.formatMessage(messages.close)}
            onClose={dismiss}
          />
        );
        return state.status === "ready" ? (
          <Alert
            actionClose={actionClose}
            key={id}
            onTimeout={dismiss}
            timeout={defaultWorkspaceReadyToastMilliseconds}
            title={intl.formatMessage(messages.defaultWorkspaceAddedToast, {
              name,
            })}
            variant="success"
          />
        ) : (
          // No retry action: HyperShell retries a failed membership
          // (GTW-ACC-19).
          <Alert
            actionClose={actionClose}
            key={id}
            onTimeout={dismiss}
            timeout={defaultWorkspaceFailedToastMilliseconds}
            title={intl.formatMessage(messages.defaultWorkspaceFailedToast, {
              name,
            })}
            variant="danger"
          >
            {intl.formatMessage(messages.accessDefaultWorkspaceFailedDetail, {
              reason: failedReason(intl.formatMessage, state),
            })}
          </Alert>
        );
      })}
    </AlertGroup>
  );
}
