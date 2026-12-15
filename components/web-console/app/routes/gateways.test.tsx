import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { MemoryRouter, Route, Routes } from "react-router";
import { describe, expect, it, vi } from "vitest";

import type * as GatewayUi from "@openshift-online/hypershell-gateway-management-ui";
import { englishMessages } from "../i18n/catalog";

vi.mock("@openshift-online/hypershell-gateway-management-ui", async () => {
  const actual = await vi.importActual<typeof GatewayUi>(
    "@openshift-online/hypershell-gateway-management-ui",
  );
  return {
    ...actual,
    GatewaysPage: ({
      collectionState,
      deletedGatewayName,
      onDismissDeletedGateway,
    }: {
      collectionState: { page: number; search: string };
      deletedGatewayName?: string;
      onDismissDeletedGateway?: () => void;
    }) => {
      const renderedCollectionState = `${collectionState.search}:${String(
        collectionState.page,
      )}`;
      const dismissLabel = "Close delete result";
      return (
        <>
          <div data-testid="gateways-page">{renderedCollectionState}</div>
          <output data-testid="deleted-gateway">{deletedGatewayName}</output>
          <button onClick={onDismissDeletedGateway} type="button">
            {dismissLabel}
          </button>
        </>
      );
    },
  };
});

import GatewaysRoute from "./gateways";

function renderRoute(path: string, state?: { deletedGatewayName: string }) {
  const [pathname = path, query] = path.split("?");
  const initialEntry = { pathname, search: query ? `?${query}` : "", state };
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route element={<GatewaysRoute />} path="/gateways" />
        </Routes>
      </MemoryRouter>
    </IntlProvider>,
  );
}

describe("GatewaysRoute", () => {
  it("restores the gateway-list query state", () => {
    renderRoute("/gateways?q=team&page=2");

    expect(screen.getByTestId("gateways-page").textContent).toBe("team:2");
  });

  // Verifies: WEB-GLIS-32.02, WEB-GLIS-32.03
  it("clears the delete result from navigation state when the toast closes", async () => {
    const user = userEvent.setup();
    renderRoute("/gateways?q=team&page=2", { deletedGatewayName: "gw-alpha" });

    expect(screen.getByTestId("deleted-gateway").textContent).toBe("gw-alpha");

    await user.click(
      screen.getByRole("button", { name: "Close delete result" }),
    );

    expect(screen.getByTestId("deleted-gateway").textContent).toBe("");
    expect(screen.getByTestId("gateways-page").textContent).toBe("team:2");
  });
});
