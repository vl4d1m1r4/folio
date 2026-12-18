import {
  createContext,
  useContext,
  useState,
  useEffect,
  type ReactNode,
} from "react";
import { adminApi } from "../api/client";

/** "checking" until GET /auth/me answers on load. */
export type AuthStatus = "checking" | "in" | "out";

interface AuthContextValue {
  status: AuthStatus;
  isAuthenticated: boolean;
  /** "mfa" means the password was right and a 2FA code is still needed. */
  login: (username: string, password: string) => Promise<"ok" | "mfa">;
  completeTwoFactor: (code: string) => Promise<void>;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue>({
  status: "checking",
  isAuthenticated: false,
  login: async () => "ok",
  completeTwoFactor: async () => {},
  logout: async () => {},
});

// Pre-cookie versions kept the JWT here; remove any leftover copy.
const LEGACY_TOKEN_KEY = "blog_admin_token";

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>("checking");

  // The session cookie is HttpOnly, so ask the server whether it is valid.
  useEffect(() => {
    localStorage.removeItem(LEGACY_TOKEN_KEY);
    let cancelled = false;
    adminApi
      .me()
      .then(() => !cancelled && setStatus("in"))
      .catch(() => !cancelled && setStatus("out"));
    return () => {
      cancelled = true;
    };
  }, []);

  async function login(
    username: string,
    password: string,
  ): Promise<"ok" | "mfa"> {
    const res = await adminApi.login(username, password);
    if (res.mfa_required) return "mfa";
    setStatus("in");
    return "ok";
  }

  async function completeTwoFactor(code: string) {
    await adminApi.loginTwoFactor(code);
    setStatus("in");
  }

  async function logout() {
    try {
      await adminApi.logout();
    } catch {
      // The cookie expires on its own; still leave the admin.
    }
    setStatus("out");
  }

  useEffect(() => {
    function handleUnauthorized() {
      setStatus("out");
    }
    window.addEventListener("auth:unauthorized", handleUnauthorized);
    return () =>
      window.removeEventListener("auth:unauthorized", handleUnauthorized);
  }, []);

  return (
    <AuthContext.Provider
      value={{ status, isAuthenticated: status === "in", login, completeTwoFactor, logout }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  return useContext(AuthContext);
}
