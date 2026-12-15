import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { describe, expect, it, vi } from "vitest";

import type * as GatewayUi from "@openshift-online/hypershell-gateway-management-ui";
import { englishMessages } from "../i18n/catalog";

// Plain labels kept out of JSX literals so the formatjs lint stays quiet in
// this framework-level test.
const SEARCH_DANA = "search dana";
const OPEN_PAGE_TWO = "open page 2";
const CORRECT_PAGE = "correct page";

vi.mock("@openshift-online/hypershell-gateway-management-ui", async () => {
  const actual = await vi.importActual<typeof GatewayUi>(
    "@openshift-online/hypershell-gateway-management-ui",
  );
  return {
    ...actual,
    GatewaysPage: ({
      collectionState,
      deletedGatewayName,
      onCollectionStateChange,
      onDismissDeletedGateway,
    }: {
      collectionState: GatewayUi.GatewayListRequest;
      deletedGatewayName?: string;
      onCollectionStateChange?: (
        state: GatewayUi.GatewayListRequest,
        reason: "filter" | "page" | "page-correction",
      ) => void;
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
          <button
            onClick={() => {
              onCollectionStateChange?.(
                { ...collectionState, page: 1, search: "dana" },
                "filter",
              );
            }}
            type="button"
          >
            {SEARCH_DANA}
          </button>
          <button
            onClick={() => {
              onCollectionStateChange?.(
                { ...collectionState, page: 2 },
                "page",
              );
            }}
            type="button"
          >
            {OPEN_PAGE_TWO}
          </button>
          <button
            onClick={() => {
              onCollectionStateChange?.(
                { ...collectionState, page: 3 },
                "page-correction",
              );
            }}
            type="button"
          >
            {CORRECT_PAGE}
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
  const router = createMemoryRouter(
    [{ element: <GatewaysRoute />, path: "/gateways" }],
    { initialEntries: [initialEntry] },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <RouterProvider router={router} />
    </IntlProvider>,
  );
  return router;
}

describe("GatewaysRoute", () => {
  it("restores the gateway-list query state", () => {
    renderRoute("/gateways?q=team&page=2");

    expect(screen.getByTestId("gateways-page").textContent).toBe("team:2");
  });

  // Verifies: WEB-GLIS-06.04
  it("requests no search for a q of 3000 characters", () => {
    renderRoute(`/gateways?q=${"a".repeat(3000)}&page=2`);

    expect(screen.getByTestId("gateways-page").textContent).toBe(":2");
  });

  // Verifies: WEB-GLIS-06.04
  it("keeps a q of 128 characters", () => {
    const search = "a".repeat(128);
    renderRoute(`/gateways?q=${search}`);

    expect(screen.getByTestId("gateways-page").textContent).toBe(`${search}:1`);
  });

  // Verifies: WEB-GLIS-06, WEB-DATA-05.02
  it("replaces history for a search and adds history for a page", async () => {
    const user = userEvent.setup();
    const router = renderRoute("/gateways?page=3&utm=mail");

    await user.click(screen.getByRole("button", { name: SEARCH_DANA }));

    expect(router.state.historyAction).toBe("REPLACE");
    expect(router.state.location.search).toBe("?utm=mail&q=dana");

    await user.click(screen.getByRole("button", { name: OPEN_PAGE_TWO }));

    expect(router.state.historyAction).toBe("PUSH");
    expect(router.state.location.search).toBe("?utm=mail&q=dana&page=2");
    expect(screen.getByTestId("gateways-page").textContent).toBe("dana:2");

    await act(async () => {
      await router.navigate(-1);
    });

    expect(router.state.location.search).toBe("?utm=mail&q=dana");
  });

  // Verifies: WEB-DATA-05
  it("replaces history when the page is corrected", async () => {
    const user = userEvent.setup();
    const router = renderRoute("/gateways?page=9");

    await user.click(screen.getByRole("button", { name: CORRECT_PAGE }));

    expect(router.state.historyAction).toBe("REPLACE");
    expect(router.state.location.search).toBe("?page=3");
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
