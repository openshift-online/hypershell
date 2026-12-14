import { describe, expect, it, vi } from "vitest";

import { createSessionAdapter } from "./session-adapter";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    headers: { "content-type": "application/json" },
    status,
  });
}

describe("session adapter", () => {
  it("maps an authenticated session resource to camelCase identity", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(
        jsonResponse({
          authenticated: true,
          expires_at: 1_723_401_600,
          roles: ["hypershell-admins", 42],
          user: {
            email: "admin@example.test",
            name: "Admin User",
            preferred_username: "admin",
            sub: "user-123",
          },
        }),
      );

    const session =
      await createSessionAdapter(fetchImplementation).getSession();

    expect(fetchImplementation).toHaveBeenCalledWith(
      "/auth/session",
      expect.objectContaining({ credentials: "same-origin" }),
    );
    expect(session).toEqual({
      authenticated: true,
      authEnabled: true,
      expiresAt: 1_723_401_600,
      roles: ["hypershell-admins"],
      user: {
        email: "admin@example.test",
        name: "Admin User",
        preferredUsername: "admin",
        sub: "user-123",
      },
    });
  });

  it("treats an unauthenticated resource as no session", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(jsonResponse({ authenticated: false }));

    const session =
      await createSessionAdapter(fetchImplementation).getSession();

    expect(session).toEqual({
      authenticated: false,
      authEnabled: true,
      roles: [],
    });
  });

  it("treats an absent endpoint (no-auth mode) as no session", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(new Response("not found", { status: 404 }));

    const session =
      await createSessionAdapter(fetchImplementation).getSession();

    expect(session).toEqual({
      authenticated: false,
      authEnabled: false,
      roles: [],
    });
  });

  // Verifies: WEB-UDOC-03
  it("reports a network failure as an unreadable session, not no-auth mode", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockRejectedValue(new Error("network down"));

    await expect(
      createSessionAdapter(fetchImplementation).getSession(),
    ).rejects.toThrow("The browser session could not be read.");
  });

  // Verifies: SEC-OIDC-16
  it("maps a session_store_unavailable 503 to an unavailable session", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(
        new Response(JSON.stringify({ error: "session_store_unavailable" }), {
          headers: {
            "cache-control": "no-store",
            "content-type": "application/json",
            "retry-after": "7",
          },
          status: 503,
        }),
      );

    const session =
      await createSessionAdapter(fetchImplementation).getSession();

    expect(session).toEqual({
      authenticated: false,
      authEnabled: true,
      roles: [],
      unavailable: { retryAfterSeconds: 7 },
    });
  });

  // Verifies: SEC-OIDC-16
  it("treats any 503 as unavailable and defaults an unusable Retry-After", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(new Response("upstream down", { status: 503 }))
      .mockResolvedValueOnce(
        new Response(null, {
          headers: { "retry-after": "Wed, 21 Oct 2026 07:28:00 GMT" },
          status: 503,
        }),
      )
      .mockResolvedValueOnce(
        new Response(null, { headers: { "retry-after": "3600" }, status: 503 }),
      );
    const adapter = createSessionAdapter(fetchImplementation);

    expect((await adapter.getSession()).unavailable).toEqual({
      retryAfterSeconds: 5,
    });
    expect((await adapter.getSession()).unavailable).toEqual({
      retryAfterSeconds: 5,
    });
    expect((await adapter.getSession()).unavailable).toEqual({
      retryAfterSeconds: 60,
    });
  });

  it("treats other server errors as no session", async () => {
    const fetchImplementation = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValue(new Response("boom", { status: 500 }));

    const session =
      await createSessionAdapter(fetchImplementation).getSession();

    expect(session).toEqual({
      authenticated: false,
      authEnabled: true,
      roles: [],
    });
  });
});
