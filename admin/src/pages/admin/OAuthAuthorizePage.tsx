import { useRef, useState, type ReactNode } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { ApiError } from "../../api/client";
import {
  AGENT_SCOPE_HELP,
  AGENT_SCOPES,
  agentsApi,
  oauthAuthorizeInfoKey,
  type AgentScope,
  type OAuthAuthorizeInfo,
  type OAuthErrorBody,
} from "../../api/agents";
import { useAuth } from "../../contexts/AuthContext";
import { submitGuard } from "../../utils/submitGuard";

// The OAuth consent page: /oauth/authorize sends the browser here with the
// client's query. A signed-in admin approves (possibly with fewer scopes) or
// denies, and the browser goes back to the client's redirect URI.

const cardCls =
  "bg-(--color-bg-surface) border border-(--color-border) rounded-lg shadow p-6 space-y-5";
const primaryBtn = "px-4 py-2 rounded text-sm btn-accent disabled:opacity-50";
const secondaryBtn =
  "px-4 py-2 border border-(--color-border) rounded text-sm hover:bg-(--color-bg) disabled:opacity-50";

const LOOPBACK_HOSTS = new Set(["localhost", "127.0.0.1", "[::1]"]);

/** How the client's redirect URI receives access: a website, an app on this computer, or neither. */
function redirectKind(redirectUri: string | null): "web" | "local" | "unusual" {
  try {
    const u = new URL(redirectUri ?? "");
    if (u.protocol === "https:") return "web";
    if (u.protocol === "http:" && LOOPBACK_HOSTS.has(u.hostname)) return "local";
  } catch {
    // Unparsable: unusual.
  }
  return "unusual";
}

/** Send the browser to a URL the server built for the client; only ever http(s). */
function goTo(url: string) {
  try {
    const u = new URL(url);
    if (u.protocol === "https:" || u.protocol === "http:") {
      window.location.assign(u.href);
      return true;
    }
  } catch {
    // Not a URL: stay here.
  }
  return false;
}

function oauthError(e: unknown): OAuthErrorBody | null {
  if (!(e instanceof ApiError)) return null;
  const body = e.body as Partial<OAuthErrorBody> | null;
  if (body && typeof body.error === "string") return body as OAuthErrorBody;
  return null;
}

function errorMessage(e: unknown): string {
  const body = oauthError(e);
  if (body?.error === "site_url_not_configured")
    return "The site URL is not set, so apps can't connect yet. Set it in Settings → General → Url, or set SITE_URL on the server.";
  if (body?.error_description) return body.error_description;
  return e instanceof Error ? e.message : "Something went wrong.";
}

function Shell({ children }: { children: ReactNode }) {
  return (
    <div className="min-h-screen flex items-center justify-center bg-(--color-bg) px-4 py-10">
      <div className="w-full max-w-lg">{children}</div>
    </div>
  );
}

function ErrorCard({ error }: { error: unknown }) {
  const redirectTo = oauthError(error)?.redirect_to;
  return (
    <section className={cardCls}>
      <h1 className="text-xl font-semibold">This connection request can't be used</h1>
      <p role="alert" className="text-sm text-(--color-destructive)">
        {errorMessage(error)}
      </p>
      {redirectTo ? (
        <button type="button" className={secondaryBtn} onClick={() => goTo(redirectTo)}>
          Return to the app
        </button>
      ) : (
        <p className="text-sm text-(--color-muted)">
          Start the connection again from the app. You can close this page.
        </p>
      )}
    </section>
  );
}

export default function OAuthAuthorizePage() {
  const { status } = useAuth();
  const location = useLocation();

  if (status === "checking") {
    return (
      <div className="min-h-screen flex items-center justify-center text-(--color-muted)">
        Loading…
      </div>
    );
  }
  if (status === "out") {
    // Login (and its 2FA step) returns here with the query unchanged.
    const back = location.pathname + location.search;
    return <Navigate to={`/admin/login?redirect=${encodeURIComponent(back)}`} replace />;
  }
  return <Consent search={location.search} />;
}

function Consent({ search }: { search: string }) {
  const { data: info, error, isLoading } = useQuery({
    queryKey: oauthAuthorizeInfoKey(search),
    queryFn: () => agentsApi.oauthAuthorizeInfo(search),
    retry: false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });

  return (
    <Shell>
      {isLoading && <p className="text-center text-(--color-muted)">Loading…</p>}
      {error && <ErrorCard error={error} />}
      {info && <ConsentForm info={info} search={search} />}
    </Shell>
  );
}

function ConsentForm({ info, search }: { info: OAuthAuthorizeInfo; search: string }) {
  const requested = AGENT_SCOPES.filter((s) => info.requested_scopes.includes(s));
  const [scopes, setScopes] = useState<AgentScope[]>(requested);
  // Set once the browser is on its way back to the app: keep the buttons off.
  const [leaving, setLeaving] = useState(false);
  const kind = redirectKind(new URLSearchParams(search).get("redirect_uri"));

  const decide = useMutation({
    mutationFn: (approve: boolean) =>
      agentsApi.oauthDecide(search, approve, approve ? scopes : []),
    onSuccess: (res) => setLeaving(goTo(res.redirect_to)),
  });
  // One decision at a time: a double click would otherwise send two and
  // mint two codes.
  const guard = useRef(submitGuard()).current;
  const submit = (approve: boolean) => {
    if (!guard.claim()) return;
    decide.mutate(approve, { onError: () => guard.release() });
  };

  const toggle = (s: AgentScope) =>
    setScopes((cur) =>
      cur.includes(s) ? cur.filter((x) => x !== s) : requested.filter((x) => x === s || cur.includes(x)),
    );
  const busy = decide.isPending || leaving;
  const decideError = decide.error;
  const returnTo = oauthError(decideError)?.redirect_to;

  return (
    <section className={cardCls}>
      <div className="space-y-1">
        <p className="text-sm text-(--color-muted)">Connect an app</p>
        <h1 className="text-xl font-semibold break-words">
          Allow “{info.client_name || "Unnamed app"}” to build and edit this site?
        </h1>
        <p className="text-xs text-(--color-muted)">
          The app chose this name itself. Only approve a connection you just started.
        </p>
      </div>

      <div className="rounded border border-(--color-border) bg-(--color-bg) px-4 py-3">
        <p className="text-sm text-(--color-muted)">Access will be sent to</p>
        <p className="text-lg font-mono font-semibold break-all">{info.redirect_host}</p>
        {kind === "local" && (
          <p className="text-xs text-(--color-muted) mt-1">
            An app running on this computer (Claude Desktop, Claude Code, an editor…).
          </p>
        )}
      </div>
      {kind === "unusual" && (
        <div
          role="alert"
          className="rounded border border-(--color-warning) bg-(--color-warning)/10 px-4 py-3 text-sm text-(--color-text)"
        >
          This app's address is neither a secure (https) website nor an app on this computer.
          Only approve it if you know and trust it.
        </div>
      )}

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium mb-1">It asks to change:</legend>
        {requested.map((s) => (
          <label key={s} className="flex items-start gap-2 text-sm">
            <input
              type="checkbox"
              className="mt-1"
              checked={scopes.includes(s)}
              onChange={() => toggle(s)}
              disabled={busy}
            />
            <span>
              <span className="font-medium capitalize">{s}</span>
              <span className="block text-xs text-(--color-muted)">{AGENT_SCOPE_HELP[s]}</span>
            </span>
          </label>
        ))}
        <p className="text-xs text-(--color-muted)">
          Untick anything it shouldn't touch. Every change it makes can be undone in Settings →
          Agents, where you can also disconnect it.
        </p>
      </fieldset>

      {decideError && (
        <div className="space-y-2">
          <p role="alert" className="text-sm text-(--color-destructive)">
            {errorMessage(decideError)}
          </p>
          {returnTo && (
            <button type="button" className={secondaryBtn} onClick={() => goTo(returnTo)}>
              Return to the app
            </button>
          )}
        </div>
      )}

      <div className="flex justify-end gap-2">
        <button
          type="button"
          className={secondaryBtn}
          disabled={busy}
          onClick={() => submit(false)}
        >
          Deny
        </button>
        <button
          type="button"
          className={primaryBtn}
          disabled={busy || scopes.length === 0}
          onClick={() => submit(true)}
        >
          Approve
        </button>
      </div>
    </section>
  );
}
