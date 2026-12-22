import type { GatewayAccessDefaultWorkspace } from "../application/gateway-types";

/**
 * The tracked default-workspace membership of one table row as one read of the
 * list reports it (WEB-ACC-05, WEB-GLIS-18). `state` is undefined when the row
 * has no tracked membership: an owner, admin, or openshell-admin row, an
 * opted-out or untracked row, or a status the console does not know.
 */
export interface DefaultWorkspaceRow {
  key: string;
  name: string;
  state: GatewayAccessDefaultWorkspace | undefined;
}

/** A terminal membership state that the tab observed a row change to. */
export type DefaultWorkspaceOutcomeState = Exclude<
  GatewayAccessDefaultWorkspace,
  { status: "pending" }
>;

/** One outcome toast: an observed change from `pending` to a terminal state. */
export interface DefaultWorkspaceOutcome {
  id: number;
  name: string;
  state: DefaultWorkspaceOutcomeState;
}

/**
 * The membership state that a dialog showed for its subject when it closed
 * (WEB-ACC-05 Grant access dialog, WEB-GLIS-18 setup modal). `state` is
 * undefined when the dialog showed no tracked membership.
 */
export interface DefaultWorkspaceHandoff {
  key: string;
  state: GatewayAccessDefaultWorkspace | undefined;
}

type ObservedStatus = GatewayAccessDefaultWorkspace["status"] | undefined;

/** What one tab has observed during the current visit. */
export interface DefaultWorkspaceObservation {
  /** The key of the subject whose dialog is open, which shows no toast. */
  heldKey: string | undefined;
  /** The rows of the last observed read, for a dialog handoff. */
  lastRows: readonly DefaultWorkspaceRow[];
  nextId: number;
  /** The observed status of each row on the current page. */
  observed: ReadonlyMap<string, ObservedStatus>;
  outcomes: readonly DefaultWorkspaceOutcome[];
}

export const emptyDefaultWorkspaceObservation: DefaultWorkspaceObservation = {
  heldKey: undefined,
  lastRows: [],
  nextId: 1,
  observed: new Map(),
  outcomes: [],
};

function outcomeState(
  previous: ObservedStatus,
  state: GatewayAccessDefaultWorkspace | undefined,
): DefaultWorkspaceOutcomeState | undefined {
  if (previous !== "pending" || state === undefined) {
    return undefined;
  }
  return state.status === "pending" ? undefined : state;
}

function addOutcome(
  observation: DefaultWorkspaceObservation,
  name: string,
  state: DefaultWorkspaceOutcomeState,
): DefaultWorkspaceObservation {
  return {
    ...observation,
    nextId: observation.nextId + 1,
    outcomes: [
      ...observation.outcomes,
      { id: observation.nextId, name, state },
    ],
  };
}

/**
 * Applies one read of the list that the tab observed (WEB-ACC-05 observation
 * rules). The first observation of a row is its baseline and shows no toast.
 * One observed change from `pending` to `ready` or `failed` adds one outcome,
 * except for the subject of an open dialog. A row that the read does not
 * return is forgotten, so it is a new baseline when it comes back.
 */
export function observeDefaultWorkspaceRead(
  observation: DefaultWorkspaceObservation,
  rows: readonly DefaultWorkspaceRow[],
): DefaultWorkspaceObservation {
  const observed = new Map<string, ObservedStatus>();
  let next: DefaultWorkspaceObservation = observation;
  for (const row of rows) {
    const state =
      row.key === observation.heldKey || !observation.observed.has(row.key)
        ? undefined
        : outcomeState(observation.observed.get(row.key), row.state);
    if (state) {
      next = addOutcome(next, row.name, state);
    }
    observed.set(row.key, row.state?.status);
  }
  return { ...next, lastRows: rows, observed };
}

/** Holds back the toast of a dialog's subject while the dialog is open. */
export function holdDefaultWorkspaceRow(
  observation: DefaultWorkspaceObservation,
  key: string,
): DefaultWorkspaceObservation {
  return { ...observation, heldKey: key };
}

/**
 * Releases a dialog's subject when the dialog closes. The state that the
 * dialog last showed becomes the observed state of the row, so an outcome the
 * dialog showed shows no toast. When the dialog still showed `pending`, the
 * tab's own reads decide: an outcome that the tab read while the dialog was
 * open shows its toast now, and a later one shows its toast when it is read.
 */
export function releaseDefaultWorkspaceRow(
  observation: DefaultWorkspaceObservation,
  handoff: DefaultWorkspaceHandoff | undefined,
): DefaultWorkspaceObservation {
  const released = { ...observation, heldKey: undefined };
  if (!handoff) {
    return released;
  }
  const observed = new Map(observation.observed);
  observed.set(handoff.key, handoff.state?.status);
  const next = { ...released, observed };
  // A row that the last read did not return, for example because the read
  // after the grant is still in flight, is compared with the dialog's state
  // by the next read that returns it; a read without it forgets it.
  const row = observation.lastRows.find(({ key }) => key === handoff.key);
  if (!row || handoff.state?.status !== "pending") {
    return next;
  }
  observed.set(row.key, row.state?.status);
  const state = outcomeState("pending", row.state);
  return state ? addOutcome(next, row.name, state) : next;
}

/** Removes a toast that the user closed or that timed out. */
export function dismissDefaultWorkspaceOutcome(
  observation: DefaultWorkspaceObservation,
  id: number,
): DefaultWorkspaceObservation {
  return {
    ...observation,
    outcomes: observation.outcomes.filter((outcome) => outcome.id !== id),
  };
}
