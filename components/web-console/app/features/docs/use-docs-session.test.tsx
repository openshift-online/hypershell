import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { createSessionAdapter } from "../../adapters/session/session-adapter";

const fetchSession = vi.hoisted(() => vi.fn<typeof globalThis.fetch>());

vi.mock("../../composition/session-composition", () => ({
  sessionGateway: createSessionAdapter(fetchSession),
}));

const { useDocsSession } = await import("./use-docs-session");

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

describe("useDocsSession", () => {
  // Verifies: WEB-UDOC-03
  it("renders a session that cannot be read as signed out", async () => {
    fetchSession.mockRejectedValue(new TypeError("Failed to fetch"));

    const { result } = renderHook(() => useDocsSession(), { wrapper });

    await waitFor(() => {
      expect(result.current).toBe("signed-out");
    });
  });

  // Verifies: WEB-UDOC-03
  it("treats the absent session endpoint of no-auth mode as signed in", async () => {
    fetchSession.mockResolvedValue(new Response("", { status: 404 }));

    const { result } = renderHook(() => useDocsSession(), { wrapper });

    await waitFor(() => {
      expect(result.current).toBe("signed-in");
    });
  });
});
