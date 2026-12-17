import { render, screen, within } from "@testing-library/react";
import { IntlProvider } from "react-intl";
import { describe, expect, it } from "vitest";

import type { OperationalMetric } from "../application/dashboard-types";
import { messages } from "../messages";
import {
  AttentionRequiredCard,
  getAttentionRequiredAppearance,
} from "./dashboard-widget";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

function gateways(
  status: OperationalMetric["status"] = { degraded: 0, failed: 0 },
): OperationalMetric {
  return { id: "provisioned-gateways", status, value: "10" };
}

type SandboxCounts = Pick<
  OperationalMetric,
  "expiringSandboxes" | "idleSandboxes" | "orphanedSandboxes"
>;

const NO_SANDBOX_ATTENTION: SandboxCounts = {
  expiringSandboxes: 0,
  idleSandboxes: 0,
  orphanedSandboxes: 0,
};

function sandboxes(
  counts: SandboxCounts = NO_SANDBOX_ATTENTION,
): OperationalMetric {
  return { id: "provisioned-sandboxes", value: "6", ...counts };
}

function renderCard(
  metrics: readonly OperationalMetric[],
  failedSources?: readonly string[],
) {
  render(
    <IntlProvider locale="en" messages={messageCatalog}>
      <AttentionRequiredCard failedSources={failedSources} metrics={metrics} />
    </IntlProvider>,
  );
}

function rowValue(label: string) {
  const group = screen.getByText(label).closest("div");
  expect(group).not.toBeNull();
  return within(group as HTMLElement);
}

describe("AttentionRequiredCard", () => {
  // Verifies: WEB-OPS-30.01
  it("shows the grouped counts that are greater than zero", () => {
    renderCard([
      gateways({ degraded: 0, failed: 1 }),
      sandboxes({
        expiringSandboxes: 4,
        idleSandboxes: 0,
        orphanedSandboxes: 0,
      }),
    ]);

    expect(rowValue("Failed gateways").getByText("1")).toBeTruthy();
    expect(rowValue("Expiring sandboxes").getByText("4")).toBeTruthy();
    expect(screen.queryByText("Degraded gateways")).toBeNull();
    expect(screen.queryByText("No resources need attention")).toBeNull();
  });

  // Verifies: WEB-OPS-30.02
  it("says no resources need attention only when every count is zero", () => {
    renderCard([gateways(), sandboxes()]);

    expect(screen.getByText("No resources need attention")).toBeTruthy();
  });

  // Verifies: WEB-OPS-30.03
  it("shows the load-failed unavailable state when the source failed", () => {
    renderCard([], ["gateway-metrics"]);

    expect(screen.getByText("Metric unavailable")).toBeTruthy();
    expect(
      screen.getByText(messages.metricUnavailableLoadFailedBody.defaultMessage),
    ).toBeTruthy();
    expect(screen.queryByText("No resources need attention")).toBeNull();
  });

  // Verifies: WEB-OPS-08, WEB-OPS-30
  it("shows the no-data unavailable state when a metric is just missing", () => {
    renderCard([gateways()]);

    expect(screen.getByText("Metric unavailable")).toBeTruthy();
    expect(
      screen.getByText(messages.metricUnavailableNoDataBody.defaultMessage),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-30.05
  it("shows Unknown for a missing count", () => {
    renderCard([
      gateways(),
      sandboxes({ idleSandboxes: 0, orphanedSandboxes: 0 }),
    ]);

    expect(rowValue("Expiring sandboxes").getByText("Unknown")).toBeTruthy();
    expect(screen.queryByText("No resources need attention")).toBeNull();
  });

  // Verifies: WEB-OPS-30
  it("shows Unknown for the combined row when either count is missing", () => {
    renderCard([
      gateways(),
      sandboxes({ expiringSandboxes: 0, idleSandboxes: 2 }),
    ]);

    expect(
      rowValue("Idle or orphaned sandboxes").getByText("Unknown"),
    ).toBeTruthy();
  });
});

describe("getAttentionRequiredAppearance", () => {
  // Verifies: WEB-OPS-30.04
  it("uses danger when a gateway failed", () => {
    expect(
      getAttentionRequiredAppearance([
        gateways({ degraded: 2, failed: 1 }),
        sandboxes(),
      ]),
    ).toBe("danger");
  });

  // Verifies: WEB-OPS-30.04
  it("uses warning for degraded gateways and idle sandboxes", () => {
    expect(
      getAttentionRequiredAppearance([
        gateways({ degraded: 2, failed: 0 }),
        sandboxes({
          expiringSandboxes: 0,
          idleSandboxes: 3,
          orphanedSandboxes: 0,
        }),
      ]),
    ).toBe("warning");
  });

  // Verifies: WEB-OPS-30.02
  it("uses success when every count is present and zero", () => {
    expect(getAttentionRequiredAppearance([gateways(), sandboxes()])).toBe(
      "success",
    );
  });

  // Verifies: WEB-OPS-30.03
  it("uses unknown when the metrics failed to load", () => {
    expect(getAttentionRequiredAppearance([], ["gateway-metrics"])).toBe(
      "unknown",
    );
  });

  // Verifies: WEB-OPS-30.05
  it("uses unknown when a count is missing and none is above zero", () => {
    expect(
      getAttentionRequiredAppearance([gateways({ degraded: 0 }), sandboxes()]),
    ).toBe("unknown");
  });

  // Verifies: WEB-OPS-30.06
  it("uses unknown for an unavailable body even when a gateway failed", () => {
    expect(
      getAttentionRequiredAppearance([gateways({ degraded: 0, failed: 1 })]),
    ).toBe("unknown");
  });
});
