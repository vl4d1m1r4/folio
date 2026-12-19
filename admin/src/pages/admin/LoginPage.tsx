import { useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useAuth } from "../../contexts/AuthContext";
import { adminRedirectTarget } from "../../utils/adminRedirect";
import { useSiteIdentity } from "../../hooks/useSiteIdentity";

export default function LoginPage() {
  const { login, completeTwoFactor } = useAuth();
  const brand = useSiteIdentity();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [step, setStep] = useState<"password" | "code">("password");
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState(false);
  const [loading, setLoading] = useState(false);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    setLoading(true);
    try {
      if (step === "password") {
        if ((await login(username, password)) === "mfa") {
          setCode("");
          setRecovery(false);
          setStep("code");
          return;
        }
      } else {
        await completeTwoFactor(code);
      }
      navigate(adminRedirectTarget(searchParams.get("redirect")));
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Login failed";
      if (step === "code" && msg === "login expired, sign in again") {
        setStep("password");
      }
      setError(msg);
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="min-h-screen flex items-center justify-center bg-(--color-bg)">
      <div className="bg-(--color-bg-surface) rounded-lg shadow p-8 w-full max-w-sm border border-(--color-border)">
        <h1 className="text-2xl font-bold mb-6 text-center">{brand}</h1>
        <form onSubmit={handleSubmit} className="space-y-4">
          {step === "password" ? (
            <>
            <div>
              <label htmlFor="login-username" className="block text-sm font-medium text-(--color-muted) mb-1">
                Username
              </label>
              <input
                id="login-username"
                type="text"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className="border border-(--color-border) rounded px-3 py-2 w-full focus:outline-none focus:ring-2 focus:ring-(--color-accent) bg-(--color-bg) text-(--color-text)"
                required
                autoComplete="username"
              />
            </div>
            <div>
              <label htmlFor="login-password" className="block text-sm font-medium text-(--color-muted) mb-1">
                Password
              </label>
              <input
                id="login-password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="border border-(--color-border) rounded px-3 py-2 w-full focus:outline-none focus:ring-2 focus:ring-(--color-accent) bg-(--color-bg) text-(--color-text)"
                required
                autoComplete="current-password"
              />
            </div>
            </>
          ) : (
            <>
              <div>
                <label htmlFor="login-code" className="block text-sm font-medium text-(--color-muted) mb-1">
                  {recovery ? "Recovery code" : "Authentication code"}
                </label>
                <input
                  id="login-code"
                  type="text"
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  className="border border-(--color-border) rounded px-3 py-2 w-full focus:outline-none focus:ring-2 focus:ring-(--color-accent) bg-(--color-bg) text-(--color-text)"
                  required
                  autoFocus
                  autoCapitalize="off"
                  spellCheck={false}
                  aria-describedby={recovery ? undefined : "login-code-help"}
                  {...(recovery
                    ? { autoComplete: "off" }
                    : { inputMode: "numeric", autoComplete: "one-time-code" })}
                />
                {!recovery && (
                  <p id="login-code-help" className="text-xs text-(--color-muted) mt-1">
                    Enter the 6-digit code from your authenticator app.
                  </p>
                )}
              </div>
              <div className="flex justify-between text-sm">
                <button
                  type="button"
                  onClick={() => {
                    setRecovery(!recovery);
                    setCode("");
                    setError(null);
                  }}
                  className="text-(--color-accent) hover:underline"
                >
                  {recovery ? "Use an authenticator code" : "Use a recovery code"}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setStep("password");
                    setError(null);
                  }}
                  className="text-(--color-muted) hover:underline"
                >
                  Back
                </button>
              </div>
            </>
          )}
          {error && <p role="alert" className="text-red-600 text-sm">{error}</p>}
          <button
            type="submit"
            disabled={loading}
            className="w-full btn-accent px-4 py-2 rounded disabled:opacity-50 transition-colors"
          >
            {loading ? "Signing in…" : step === "code" ? "Verify" : "Sign in"}
          </button>
        </form>
      </div>
    </div>
  );
}
