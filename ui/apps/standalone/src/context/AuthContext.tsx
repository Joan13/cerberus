import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
} from "react";

export interface User {
  username: string;
  role: "admin" | "operator" | "viewer";
}

export interface AuthContextType {
  isAuthenticated: boolean;
  user: User | null;
  token: string | null;
  loginError: string | null;
  login: (username: string, password: string) => Promise<boolean>;
  logout: () => void;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

const TOKEN_KEY = "cerberus_auth_token";
const USER_KEY = "cerberus_auth_user";

const API_BASE =
  ((import.meta as unknown as Record<string, Record<string, string>>).env
    ?.VITE_API_URL as string | undefined) ?? "";

export const AuthProvider: React.FC<{ children: React.ReactNode }> = ({
  children,
}) => {
  const [token, setToken] = useState<string | null>(() => {
    if (typeof window !== "undefined") {
      const stored = localStorage.getItem(TOKEN_KEY);
      // Only accept tokens that look like real JWTs (3 base64url parts).
      if (stored && stored.split(".").length === 3) {
        return stored;
      }
      // Clear any stale demo tokens from before real auth was implemented.
      localStorage.removeItem(TOKEN_KEY);
      localStorage.removeItem(USER_KEY);
    }
    return null;
  });

  const [user, setUser] = useState<User | null>(() => {
    if (typeof window !== "undefined") {
      const savedUser = localStorage.getItem(USER_KEY);
      if (savedUser) {
        try {
          return JSON.parse(savedUser);
        } catch {
          // ignore parse error
        }
      }
    }
    return null;
  });

  const [loginError, setLoginError] = useState<string | null>(null);

  const clearSession = useCallback(() => {
    setToken(null);
    setUser(null);
    setLoginError(null);
    if (typeof window !== "undefined") {
      localStorage.removeItem(TOKEN_KEY);
      localStorage.removeItem(USER_KEY);
    }
  }, []);

  // Listen for unauthorized (401) events from the API client
  useEffect(() => {
    const onUnauthorized = () => {
      clearSession();
    };
    window.addEventListener("cerberus:unauthorized", onUnauthorized);
    return () => {
      window.removeEventListener("cerberus:unauthorized", onUnauthorized);
    };
  }, [clearSession]);

  // On mount / reload, verify if the stored token is still valid with the server.
  // If the server restarted with a new key or the session expired, clear immediately to show Login.
  useEffect(() => {
    if (!token) return;
    let cancelled = false;

    fetch(`${API_BASE}/api/v1/auth/me`, {
      headers: { Authorization: `Bearer ${token}` },
    })
      .then(async (res) => {
        if (cancelled) return;
        if (res.status === 401) {
          clearSession();
        } else if (res.ok) {
          const claims = await res.json().catch(() => null);
          if (claims && claims.username) {
            setUser({ username: claims.username, role: claims.role });
          }
        }
      })
      .catch(() => {
        // Network error; leave local session intact for reconnecting
      });

    return () => {
      cancelled = true;
    };
  }, [token, clearSession]);

  const isAuthenticated = !!token;

  const login = async (
    username: string,
    password: string,
  ): Promise<boolean> => {
    setLoginError(null);

    if (!username.trim() || !password.trim()) {
      setLoginError("Username and password are required.");
      return false;
    }

    try {
      const res = await fetch(`${API_BASE}/api/v1/auth/login`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username: username.trim(), password }),
      });

      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        setLoginError(
          (data as { error?: string }).error ?? "Invalid username or password.",
        );
        return false;
      }

      const data = (await res.json()) as { token: string };
      const jwt = data.token;
      if (!jwt) {
        setLoginError("Server returned an empty token.");
        return false;
      }

      // Decode the role from the token payload without verifying the signature
      // (verification happens server-side on every request).
      let role: User["role"] = "operator";
      try {
        const payload = JSON.parse(atob(jwt.split(".")[1])) as {
          role?: string;
          sub?: string;
        };
        if (
          payload.role === "admin" ||
          payload.role === "operator" ||
          payload.role === "viewer"
        ) {
          role = payload.role;
        }
      } catch {
        // leave role as operator if parsing fails
      }

      const loggedUser: User = { username: username.trim(), role };

      setToken(jwt);
      setUser(loggedUser);

      if (typeof window !== "undefined") {
        localStorage.setItem(TOKEN_KEY, jwt);
        localStorage.setItem(USER_KEY, JSON.stringify(loggedUser));
      }

      return true;
    } catch (err) {
      setLoginError("Network error – could not reach the server.");
      console.error("Login error:", err);
      return false;
    }
  };

  const logout = async () => {
    // Best-effort: tell the server we're logging out (for audit log).
    if (token) {
      try {
        await fetch(`${API_BASE}/api/v1/auth/logout`, {
          method: "POST",
          headers: { Authorization: `Bearer ${token}` },
        });
      } catch {
        // ignore network errors on logout
      }
    }
    setToken(null);
    setUser(null);
    setLoginError(null);
    if (typeof window !== "undefined") {
      localStorage.removeItem(TOKEN_KEY);
      localStorage.removeItem(USER_KEY);
    }
  };

  return (
    <AuthContext.Provider
      value={{
        isAuthenticated,
        user,
        token,
        loginError,
        login,
        logout,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
};

// eslint-disable-next-line react-refresh/only-export-components
export const useAuth = (): AuthContextType => {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error("useAuth must be used within an AuthProvider");
  }
  return context;
};
