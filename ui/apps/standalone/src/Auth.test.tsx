// @vitest-environment jsdom
// §12 — Test 8.4: validate credential rejection via the real API contract
// (HTTP responses from the backend), NOT a simple static string comparison.
// The fetch function is replaced by a stub that emulates the real cerberus-server
// auth endpoint responses: correct JWT on success, 401+JSON on bad credentials.
import React from "react";
import { describe, it, expect, afterEach, vi } from "vitest";
import { render, fireEvent, cleanup, act } from "@testing-library/react";
import { AuthProvider, useAuth } from "./context/AuthContext";

// ---------------------------------------------------------------------------
// Minimal JWT helper — produce a syntactically valid (non-signed) JWT so
// that AuthContext can decode the role from the payload.
// ---------------------------------------------------------------------------
const makeJwt = (payload: Record<string, unknown>): string => {
  const header = btoa(JSON.stringify({ alg: "HS256", typ: "JWT" }));
  const body = btoa(JSON.stringify(payload));
  return `${header}.${body}.fake-signature`;
};

// ---------------------------------------------------------------------------
// Fake backend: maps (username, password) → response
// ---------------------------------------------------------------------------
const USERS: Record<string, { password: string; role: string }> = {
  sec_operator: { password: "valid_pwd", role: "operator" },
  admin: { password: "cerberus123", role: "admin" },
};

/**
 * Builds a `fetch` stub that exactly mirrors the real cerberus-server
 * auth endpoint behaviour:
 *   POST /api/v1/auth/login → 200 + { token } | 401 + { error }
 *   POST /api/v1/auth/logout → 204
 *   GET  /api/v1/auth/me    → 200 + claims | 401
 */
function buildFakeFetch(
  activeToken: { value: string | null } = { value: null },
) {
  return vi.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
    const u = typeof url === "string" ? url : String(url);
    const method = (init?.method ?? "GET").toUpperCase();

    // -- Login ---------------------------------------------------------------
    if (u.includes("/auth/login") && method === "POST") {
      const body = JSON.parse((init?.body as string) ?? "{}") as {
        username?: string;
        password?: string;
      };
      const candidate = USERS[body.username ?? ""];
      if (candidate && candidate.password === body.password) {
        const tok = makeJwt({
          sub: body.username,
          role: candidate.role,
          exp: Math.floor(Date.now() / 1000) + 3600,
        });
        activeToken.value = tok;
        return new Response(JSON.stringify({ token: tok }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      return new Response(
        JSON.stringify({ error: "Invalid username or password." }),
        { status: 401, headers: { "Content-Type": "application/json" } },
      );
    }

    // -- Logout --------------------------------------------------------------
    if (u.includes("/auth/logout") && method === "POST") {
      activeToken.value = null;
      return new Response(null, { status: 204 });
    }

    // -- /me -----------------------------------------------------------------
    if (u.includes("/auth/me")) {
      const authHeader = (init?.headers as Record<string, string>)?.[
        "Authorization"
      ];
      const tok = authHeader?.replace("Bearer ", "");
      if (tok && tok === activeToken.value) {
        const payload = JSON.parse(atob(tok.split(".")[1])) as {
          sub?: string;
          role?: string;
        };
        return new Response(
          JSON.stringify({ username: payload.sub, role: payload.role }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }
      return new Response(JSON.stringify({ error: "unauthorized" }), {
        status: 401,
        headers: { "Content-Type": "application/json" },
      });
    }

    // Fallback — any other request returns 404
    return new Response("not found", { status: 404 });
  });
}

// ---------------------------------------------------------------------------
// Test component — surfaces all auth state as readable DOM nodes
// ---------------------------------------------------------------------------
const TestConsumer: React.FC = () => {
  const { isAuthenticated, user, token, loginError, login, logout } = useAuth();

  return (
    <div>
      <div data-testid="auth-status">
        {isAuthenticated ? "authenticated" : "unauthenticated"}
      </div>
      <div data-testid="user-name">{user?.username || "no-user"}</div>
      <div data-testid="user-role">{user?.role || "no-role"}</div>
      <div data-testid="auth-token">{token || "no-token"}</div>
      <div data-testid="auth-error">{loginError || "no-error"}</div>

      <button onClick={() => login("sec_operator", "valid_pwd")}>
        Login Operator
      </button>
      <button onClick={() => login("admin", "wrong")}>Login Wrong</button>
      <button onClick={() => login("", "")}>Login Empty</button>
      <button onClick={logout}>Logout</button>
    </div>
  );
};

// ---------------------------------------------------------------------------
// Suite
// ---------------------------------------------------------------------------
afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.restoreAllMocks();
});

describe("AuthContext & Provider Suite", () => {
  it("throws an error if useAuth is consumed outside AuthProvider", () => {
    const consoleErrorSpy = vi
      .spyOn(console, "error")
      .mockImplementation(() => {});

    expect(() => render(<TestConsumer />)).toThrow(
      "useAuth must be used within an AuthProvider",
    );

    consoleErrorSpy.mockRestore();
  });

  // §12 — 8.4: successful login hits the API and stores a real JWT
  it("authenticates user with valid credentials and sets localStorage token", async () => {
    const activeToken = { value: null as string | null };
    vi.stubGlobal("fetch", buildFakeFetch(activeToken));

    const { getByTestId, getByText } = render(
      <AuthProvider>
        <TestConsumer />
      </AuthProvider>,
    );

    await act(async () => {
      fireEvent.click(getByText("Login Operator"));
    });

    expect(getByTestId("auth-status").textContent).toBe("authenticated");
    expect(getByTestId("user-name").textContent).toBe("sec_operator");
    expect(getByTestId("user-role").textContent).toBe("operator");
    // token must be a 3-part JWT, not a hardcoded string
    const storedToken = localStorage.getItem("cerberus_auth_token");
    expect(storedToken).not.toBeNull();
    expect(storedToken!.split(".").length).toBe(3);
    expect(getByTestId("auth-token").textContent).toBe(storedToken!);
  });

  // §12 — 8.4: wrong credentials → backend 401 → UI shows the error from the API response body
  it("sets login error on wrong password (401 from API, not a static mock)", async () => {
    const activeToken = { value: null as string | null };
    vi.stubGlobal("fetch", buildFakeFetch(activeToken));

    const { getByTestId, getByText } = render(
      <AuthProvider>
        <TestConsumer />
      </AuthProvider>,
    );

    await act(async () => {
      fireEvent.click(getByText("Login Wrong"));
    });

    // The error message must come from the API response body, not a hardcoded fallback
    expect(getByTestId("auth-error").textContent).toBe(
      "Invalid username or password.",
    );
    expect(getByTestId("auth-status").textContent).toBe("unauthenticated");
    // No token must be stored
    expect(localStorage.getItem("cerberus_auth_token")).toBeNull();
  });

  // §12 — 8.4: empty inputs → early validation before the network call
  it("sets login error for empty inputs without making a network request", async () => {
    const fetchSpy = buildFakeFetch();
    vi.stubGlobal("fetch", fetchSpy);

    const { getByTestId, getByText } = render(
      <AuthProvider>
        <TestConsumer />
      </AuthProvider>,
    );

    await act(async () => {
      fireEvent.click(getByText("Login Empty"));
    });

    expect(getByTestId("auth-error").textContent).toBe(
      "Username and password are required.",
    );
    // AuthContext must NOT call fetch for empty credentials (early return)
    const loginCalls = fetchSpy.mock.calls.filter(
      (args) =>
        typeof args[0] === "string" && (args[0] as string).includes("/login"),
    );
    expect(loginCalls.length).toBe(0);
  });

  it("clears user session and token on logout", async () => {
    const activeToken = { value: null as string | null };
    vi.stubGlobal("fetch", buildFakeFetch(activeToken));

    const { getByTestId, getByText } = render(
      <AuthProvider>
        <TestConsumer />
      </AuthProvider>,
    );

    await act(async () => {
      fireEvent.click(getByText("Login Operator"));
    });

    expect(getByTestId("auth-status").textContent).toBe("authenticated");

    await act(async () => {
      fireEvent.click(getByText("Logout"));
    });

    expect(getByTestId("auth-status").textContent).toBe("unauthenticated");
    expect(getByTestId("user-name").textContent).toBe("no-user");
    expect(localStorage.getItem("cerberus_auth_token")).toBeNull();
  });
});
