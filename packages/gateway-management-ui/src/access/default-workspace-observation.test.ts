import { describe, expect, it } from "vitest";

import type { GatewayAccessDefaultWorkspace } from "../application/gateway-types";
import {
  dismissDefaultWorkspaceOutcome,
  emptyDefaultWorkspaceObservation,
  holdDefaultWorkspaceRow,
  observeDefaultWorkspaceRead,
  releaseDefaultWorkspaceRow,
  type DefaultWorkspaceObservation,
  type DefaultWorkspaceRow,
} from "./default-workspace-observation";

const pending: GatewayAccessDefaultWorkspace = { status: "pending" };
const ready: GatewayAccessDefaultWorkspace = { status: "ready" };
const failed: GatewayAccessDefaultWorkspace = {
  message: "gateway OIDC client is not ready",
  reason: "gateway_oidc_not_ready",
  status: "failed",
};

function row(
  state: GatewayAccessDefaultWorkspace | undefined,
  key = "u-dana",
  name = "Dana Scully",
): DefaultWorkspaceRow {
  return { key, name, state };
}

function observeAll(
  ...reads: (readonly DefaultWorkspaceRow[])[]
): DefaultWorkspaceObservation {
  return reads.reduce<DefaultWorkspaceObservation>(
    observeDefaultWorkspaceRead,
    emptyDefaultWorkspaceObservation,
  );
}

describe("default-workspace observation", () => {
  // Verifies: WEB-ACC-05.09, WEB-ACC-05.13
  it("adds one outcome for each observed change from pending", () => {
    const observation = observeAll(
      [row(pending), row(pending, "u-finn", "finn")],
      [row(ready), row(failed, "u-finn", "finn")],
      [row(ready), row(failed, "u-finn", "finn")],
    );

    expect(observation.outcomes).toEqual([
      { id: 1, name: "Dana Scully", state: ready },
      { id: 2, name: "finn", state: failed },
    ]);
  });

  // Verifies: WEB-ACC-05.14, WEB-ACC-05.15
  it("uses the first observation of a row as its baseline", () => {
    expect(observeAll([row(ready)], [row(ready)]).outcomes).toEqual([]);
    expect(observeAll([row(failed)], [row(failed)]).outcomes).toEqual([]);
  });

  // Verifies: WEB-ACC-05.09
  it("shows no outcome for a row that leaves the user tier or the page", () => {
    expect(observeAll([row(pending)], [row(undefined)]).outcomes).toEqual([]);
    expect(observeAll([row(pending)], []).outcomes).toEqual([]);
  });

  // Verifies: WEB-ACC-05.09
  it("forgets a row that a read no longer returns", () => {
    // The row left the page while pending and came back ready: the return is
    // a new baseline, so the change was not observed.
    expect(
      observeAll([row(pending)], [], [row(ready)]).outcomes,
    ).toEqual([]);
  });

  // Verifies: WEB-ACC-05.17
  it("re-arms the outcome when a row is pending again", () => {
    const observation = observeAll(
      [row(undefined)],
      [row(pending)],
      [row(ready)],
      [row(undefined)],
      [row(pending)],
      [row(failed)],
    );

    expect(observation.outcomes.map(({ state }) => state)).toEqual([
      ready,
      failed,
    ]);
  });

  it("removes a dismissed outcome and keeps IDs unique", () => {
    const observation = observeAll(
      [row(pending), row(pending, "u-finn", "finn")],
      [row(ready), row(ready, "u-finn", "finn")],
    );
    const dismissed = dismissDefaultWorkspaceOutcome(observation, 1);

    expect(dismissed.outcomes.map(({ id }) => id)).toEqual([2]);
    expect(dismissed.nextId).toBe(3);
  });

  // Verifies: WEB-ACC-05.16
  it("shows no outcome for a held row and none after a handoff that showed it", () => {
    const held = holdDefaultWorkspaceRow(
      observeAll([row(undefined, "u-owner", "Olivia")]),
      "u-dana",
    );
    const afterReads = [[row(pending)], [row(ready)]].reduce(
      observeDefaultWorkspaceRead,
      held,
    );
    expect(afterReads.outcomes).toEqual([]);

    const released = releaseDefaultWorkspaceRow(afterReads, {
      key: "u-dana",
      state: ready,
    });
    expect(released.heldKey).toBeUndefined();
    expect(released.outcomes).toEqual([]);
    expect(observeDefaultWorkspaceRead(released, [row(ready)]).outcomes).toEqual(
      [],
    );
  });

  // Verifies: WEB-ACC-05.16, WEB-GLIS-18.12
  it("takes the dialog's outcome when the tab last read the row as pending", () => {
    const held = holdDefaultWorkspaceRow(
      emptyDefaultWorkspaceObservation,
      "u-dana",
    );
    const released = releaseDefaultWorkspaceRow(
      observeDefaultWorkspaceRead(held, [row(pending)]),
      { key: "u-dana", state: ready },
    );

    expect(released.outcomes).toEqual([]);
    expect(
      observeDefaultWorkspaceRead(released, [row(ready)]).outcomes,
    ).toEqual([]);
  });

  // Verifies: WEB-ACC-05.16
  it("reports the outcome the dialog did not show after it closes", () => {
    const held = holdDefaultWorkspaceRow(
      emptyDefaultWorkspaceObservation,
      "u-dana",
    );
    const pendingRead = observeDefaultWorkspaceRead(held, [row(pending)]);
    const released = releaseDefaultWorkspaceRow(pendingRead, {
      key: "u-dana",
      state: pending,
    });
    expect(released.outcomes).toEqual([]);
    expect(
      observeDefaultWorkspaceRead(released, [row(ready)]).outcomes,
    ).toEqual([{ id: 1, name: "Dana Scully", state: ready }]);

    // The tab already read the outcome while the dialog still showed pending.
    const readyRead = observeDefaultWorkspaceRead(held, [row(ready)]);
    expect(
      releaseDefaultWorkspaceRow(readyRead, { key: "u-dana", state: pending })
        .outcomes,
    ).toEqual([{ id: 1, name: "Dana Scully", state: ready }]);
  });

  // Verifies: WEB-GLIS-18.12
  it("compares the next read with the dialog state when the row was not read yet", () => {
    const released = releaseDefaultWorkspaceRow(
      holdDefaultWorkspaceRow(emptyDefaultWorkspaceObservation, "u-dana"),
      { key: "u-dana", state: pending },
    );

    expect(
      observeDefaultWorkspaceRead(released, [row(failed)]).outcomes,
    ).toEqual([{ id: 1, name: "Dana Scully", state: failed }]);
  });

  it("releases a dialog without a handoff", () => {
    const released = releaseDefaultWorkspaceRow(
      holdDefaultWorkspaceRow(emptyDefaultWorkspaceObservation, "u-dana"),
      undefined,
    );

    expect(released.heldKey).toBeUndefined();
    expect(released.outcomes).toEqual([]);
  });
});
