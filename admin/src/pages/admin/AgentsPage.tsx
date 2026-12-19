import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError } from "../../api/client";
import {
  AGENT_CHANGE_SETS_KEY,
  AGENT_CONNECTION_KEY,
  AGENT_GRANTS_KEY,
  AGENT_SCOPES,
  AGENT_SETTINGS_KEY,
  AGENT_TOKENS_KEY,
  agentsApi,
  type AgentScope,
  type ChangeSet,
  type CreatedAgentToken,
  type UndoConflictBody,
  type UndoPartialBody,
} from "../../api/agents";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 w-full text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";
const labelCls = "block text-sm font-medium text-(--color-muted) mb-1";
const cardCls =
  "bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-5 space-y-4";
const primaryBtn = "px-4 py-2 rounded text-sm btn-accent disabled:opacity-50";
const secondaryBtn =
  "px-3 py-1.5 border border-(--color-border) rounded text-sm hover:bg-(--color-bg) disabled:opacity-50";
const dangerBtn =
  "px-3 py-1.5 border border-(--color-destructive) text-(--color-destructive) rounded text-sm disabled:opacity-50";
const codeCls =
  "flex-1 min-w-0 overflow-x-auto whitespace-pre font-mono text-xs p-3 rounded bg-(--color-bg) border border-(--color-border)";
const thCls = "py-2 pr-4 font-medium";
const tdCls = "py-2 pr-4 align-top";

const SCOPE_HELP: Record<AgentScope, string> = {
  content: "Pages, articles, media uploads, UI strings",
  design: "Theme, header, footer and layout blocks, navigation, block patterns",
  settings: "Site settings (except the URL), languages, shop settings, robots.txt",
  code: "Custom CSS, JS and HTML on every page",
  catalog: "Products, categories, staff",
  booking: "Calendars, availability, booking settings",
};

const EXPIRY_OPTIONS = [
  { label: "Never", value: "never" },
  { label: "30 days", value: "30" },
  { label: "90 days", value: "90" },
  { label: "365 days", value: "365" },
] as const;

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : "Something went wrong.";
}

function when(iso: string | null): string {
  return iso ? new Date(iso).toLocaleString() : "Never";
}

function Alert({ children }: { children: ReactNode }) {
  return <p role="alert" className="text-sm text-(--color-destructive)">{children}</p>;
}

export default function AgentsPage() {
  // The token just created: shown once, and filled into the connect snippets.
  const [created, setCreated] = useState<CreatedAgentToken | null>(null);
  return (
    <div className="max-w-4xl space-y-6">
      <div>
        <h1 className="text-2xl font-bold">Settings → Agents</h1>
        <p className="text-sm text-(--color-muted)">
          Let AI agents (Claude Code, Claude Desktop, Cursor…) build and edit this site
          through its MCP server. Every change they make can be undone here.
        </p>
      </div>
      <ConnectCard token={created?.token} />
      <TokensCard created={created} onCreated={setCreated} />
      <GrantsCard />
      <ActivityCard />
    </div>
  );
}

// ── Connect an agent ──────────────────────────────────────────────────────────

function ConnectCard({ token }: { token?: string }) {
  const { data: conn, isLoading, error } = useQuery({
    queryKey: AGENT_CONNECTION_KEY,
    queryFn: agentsApi.getConnection,
  });
  const tok = token ?? "<token>";

  return (
    <section className={cardCls}>
      <h2 className="text-lg font-semibold">Connect an agent</h2>
      {isLoading && <p className="text-sm text-(--color-muted)">Loading…</p>}
      {error && <Alert>{errorText(error)}</Alert>}
      {conn && !conn.oauth_ready && (
        <div role="alert"
          className="rounded border border-(--color-warning) bg-(--color-warning)/10 px-4 py-3 text-sm text-(--color-text) space-y-1">
          <p className="font-medium">The site URL is not set, so agents can't connect yet.</p>
          <p>
            Set your site's public address in{" "}
            <Link to="/admin/settings" className="underline text-(--color-accent)">
              Settings → General → Url
            </Link>{" "}
            (for example <code>https://www.example.com</code>), or set the{" "}
            <code>SITE_URL</code> environment variable on the server. The MCP URL appears
            here once it is set.
          </p>
        </div>
      )}
      {conn?.oauth_ready && (
        <>
          <div>
            <p className={labelCls}>MCP server URL</p>
            <Snippet text={conn.mcp_url} />
            {conn.site_url_note && (
              <p className="text-xs text-(--color-muted) mt-1">{conn.site_url_note}</p>
            )}
          </div>
          <div>
            <p className={labelCls}>Claude Code</p>
            <Snippet
              text={`claude mcp add --transport http folio ${conn.mcp_url} --header "Authorization: Bearer ${tok}"`}
            />
          </div>
          <div>
            <p className={labelCls}>Claude Desktop / claude.ai</p>
            <p className="text-sm">
              Open <span className="font-medium">Settings → Connectors → Add custom connector</span>{" "}
              and paste the MCP server URL above. You'll be asked to sign in here and approve
              the connection; no token is needed.
            </p>
          </div>
          <div>
            <p className={labelCls}>Claude Code, shared with your team (.mcp.json in the project)</p>
            <Snippet
              text={JSON.stringify(
                { mcpServers: { folio: { type: "http", url: conn.mcp_url, headers: { Authorization: "Bearer ${FOLIO_TOKEN}" } } } },
                null,
                2,
              )}
            />
            <p className="text-xs text-(--color-muted) mt-1">
              Safe to commit: each developer sets <code>FOLIO_TOKEN</code> in their environment to their own token.
            </p>
          </div>
          <div>
            <p className={labelCls}>Cursor (~/.cursor/mcp.json)</p>
            <Snippet
              text={JSON.stringify(
                { mcpServers: { folio: { url: conn.mcp_url, headers: { Authorization: `Bearer ${tok}` } } } },
                null,
                2,
              )}
            />
          </div>
          <div>
            <p className={labelCls}>VS Code (.vscode/mcp.json)</p>
            <Snippet
              text={JSON.stringify(
                { servers: { folio: { type: "http", url: conn.mcp_url, headers: { Authorization: `Bearer ${tok}` } } } },
                null,
                2,
              )}
            />
          </div>
          <p className="text-xs text-(--color-muted)">
            {token
              ? "The snippets contain the token you just created."
              : "Replace <token> with an API token created below."}
          </p>
        </>
      )}
    </section>
  );
}

function Snippet({ text }: { text: string }) {
  return (
    <div className="flex items-start gap-2">
      <pre className={codeCls}>{text}</pre>
      <CopyButton text={text} />
    </div>
  );
}

function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  function show(s: "copied" | "failed") {
    setState(s);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setState("idle"), 1500);
  }

  return (
    <button type="button" className={`${secondaryBtn} shrink-0`}
      onClick={() => {
        // navigator.clipboard is missing outside secure contexts (plain-HTTP hosts).
        if (!navigator.clipboard) return show("failed");
        navigator.clipboard.writeText(text).then(() => show("copied"), () => show("failed"));
      }}>
      {state === "copied" ? "Copied" : state === "failed" ? "Copy failed" : label}
    </button>
  );
}

// ── API tokens ────────────────────────────────────────────────────────────────

function TokensCard({ created, onCreated }: {
  created: CreatedAgentToken | null;
  onCreated: (t: CreatedAgentToken | null) => void;
}) {
  const qc = useQueryClient();
  const { data: tokens, error } = useQuery({
    queryKey: AGENT_TOKENS_KEY,
    queryFn: agentsApi.listTokens,
  });
  const [revokeError, setRevokeError] = useState<string | null>(null);
  const revoke = useMutation({
    mutationFn: agentsApi.revokeToken,
    onSuccess: () => qc.invalidateQueries({ queryKey: AGENT_TOKENS_KEY }),
    onError: (e) => setRevokeError(errorText(e)),
  });

  return (
    <section className={cardCls}>
      <h2 className="text-lg font-semibold">API tokens</h2>
      <p className="text-sm text-(--color-muted)">
        For agents configured with a header (Claude Code, Cursor, VS Code, scripts). A token
        acts with the scopes you give it; anyone holding it can change those parts of the site.
      </p>
      {created ? (
        <div className="space-y-3">
          <p role="status"
            className="rounded border border-(--color-warning) bg-(--color-warning)/10 px-4 py-3 text-sm text-(--color-text)">
            Copy the token for <span className="font-medium">{created.name}</span> now. It won't
            be shown again.
          </p>
          <Snippet text={created.token} />
          <button type="button" className={primaryBtn} onClick={() => onCreated(null)}>
            Done
          </button>
        </div>
      ) : (
        <CreateTokenForm onCreated={(t) => {
          qc.invalidateQueries({ queryKey: AGENT_TOKENS_KEY });
          onCreated(t);
        }} />
      )}

      {error && <Alert>{errorText(error)}</Alert>}
      {revokeError && <Alert>{revokeError}</Alert>}
      {tokens && tokens.length === 0 && (
        <p className="text-sm text-(--color-muted)">No API tokens yet.</p>
      )}
      {tokens && tokens.length > 0 && (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-left text-(--color-muted) border-b border-(--color-border)">
                <th className={thCls}>Name</th>
                <th className={thCls}>Scopes</th>
                <th className={thCls}>Created by</th>
                <th className={thCls}>Expires</th>
                <th className={thCls}>Last used</th>
                <th className="py-2" />
              </tr>
            </thead>
            <tbody>
              {tokens.map((t) => (
                <tr key={t.id} className="border-b border-(--color-border) last:border-0">
                  <td className={`${tdCls} font-medium`}>{t.name}</td>
                  <td className={tdCls}>{scopeText(t.scopes)}</td>
                  <td className={tdCls}>{t.owner}</td>
                  <td className={tdCls}>{when(t.expires_at)}</td>
                  <td className={tdCls}>{when(t.last_used_at)}</td>
                  <td className="py-2 text-right">
                    <button type="button" className={dangerBtn} disabled={revoke.isPending}
                      onClick={() => {
                        setRevokeError(null);
                        if (confirm(`Revoke the token "${t.name}"? Agents using it stop working at once.`))
                          revoke.mutate(t.id);
                      }}>
                      Revoke
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function scopeText(scopes: AgentScope[]): string {
  return scopes.length === AGENT_SCOPES.length ? "Full builder access" : scopes.join(", ");
}

function CreateTokenForm({ onCreated }: { onCreated: (t: CreatedAgentToken) => void }) {
  const [name, setName] = useState("");
  const [scopes, setScopes] = useState<AgentScope[]>([...AGENT_SCOPES]);
  const [expiry, setExpiry] = useState<(typeof EXPIRY_OPTIONS)[number]["value"]>("never");
  const [error, setError] = useState<string | null>(null);

  const create = useMutation({
    mutationFn: () =>
      agentsApi.createToken({
        name: name.trim(),
        scopes,
        expires_in_days: expiry === "never" ? null : (Number(expiry) as 30 | 90 | 365),
      }),
    gcTime: 0, // the response carries the plaintext token
    onSuccess: (t) => {
      setName("");
      setScopes([...AGENT_SCOPES]);
      setExpiry("never");
      onCreated(t);
    },
    onError: (e) => setError(errorText(e)),
  });

  const all = scopes.length === AGENT_SCOPES.length;
  function toggle(s: AgentScope) {
    setScopes((cur) =>
      cur.includes(s) ? cur.filter((x) => x !== s) : AGENT_SCOPES.filter((x) => x === s || cur.includes(x)),
    );
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    if (scopes.length === 0) {
      setError("Choose at least one scope.");
      return;
    }
    create.mutate();
  }

  return (
    <form onSubmit={submit} className="space-y-4 border-b border-(--color-border) pb-5">
      <div className="grid gap-4 sm:grid-cols-[1fr_12rem]">
        <div>
          <label className={labelCls} htmlFor="token-name">Name</label>
          <input id="token-name" required maxLength={100} placeholder="e.g. Claude Code on my laptop"
            value={name} onChange={(e) => setName(e.target.value)} className={inputCls} />
        </div>
        <div>
          <label className={labelCls} htmlFor="token-expiry">Expires</label>
          <select id="token-expiry" value={expiry} className={inputCls}
            onChange={(e) => setExpiry(e.target.value as typeof expiry)}>
            {EXPIRY_OPTIONS.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
          </select>
        </div>
      </div>
      <fieldset className="space-y-2">
        <legend className={labelCls}>Scopes</legend>
        <label className="flex items-center gap-2 text-sm font-medium">
          <input type="checkbox" checked={all}
            onChange={() => setScopes(all ? [] : [...AGENT_SCOPES])} />
          Full builder access
        </label>
        <div className="grid gap-2 sm:grid-cols-2 pl-6">
          {AGENT_SCOPES.map((s) => (
            <label key={s} className="flex items-start gap-2 text-sm">
              <input type="checkbox" className="mt-1" checked={scopes.includes(s)} onChange={() => toggle(s)} />
              <span>
                <span className="font-medium">{s}</span>
                <span className="block text-xs text-(--color-muted)">{SCOPE_HELP[s]}</span>
              </span>
            </label>
          ))}
        </div>
      </fieldset>
      {error && <Alert>{error}</Alert>}
      <button type="submit" disabled={create.isPending} className={primaryBtn}>
        {create.isPending ? "Creating…" : "Create token"}
      </button>
    </form>
  );
}

// ── Connected apps ────────────────────────────────────────────────────────────

function GrantsCard() {
  const qc = useQueryClient();
  const { data: grants, error } = useQuery({
    queryKey: AGENT_GRANTS_KEY,
    queryFn: agentsApi.listGrants,
  });
  const [revokeError, setRevokeError] = useState<string | null>(null);
  const revoke = useMutation({
    mutationFn: agentsApi.revokeGrant,
    onSuccess: () => qc.invalidateQueries({ queryKey: AGENT_GRANTS_KEY }),
    onError: (e) => setRevokeError(errorText(e)),
  });

  return (
    <section className={cardCls}>
      <h2 className="text-lg font-semibold">Connected apps</h2>
      <p className="text-sm text-(--color-muted)">
        Apps you approved through "Add custom connector" (Claude Desktop, claude.ai and others).
      </p>
      {error && <Alert>{errorText(error)}</Alert>}
      {revokeError && <Alert>{revokeError}</Alert>}
      {grants && grants.length === 0 && (
        <p className="text-sm text-(--color-muted)">No connected apps.</p>
      )}
      {grants && grants.length > 0 && (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-left text-(--color-muted) border-b border-(--color-border)">
                <th className={thCls}>App</th>
                <th className={thCls}>Scopes</th>
                <th className={thCls}>Approved by</th>
                <th className={thCls}>Last used</th>
                <th className="py-2" />
              </tr>
            </thead>
            <tbody>
              {grants.map((g) => (
                <tr key={g.id} className="border-b border-(--color-border) last:border-0">
                  <td className={`${tdCls} font-medium`}>{g.client_name}</td>
                  <td className={tdCls}>{scopeText(g.scopes)}</td>
                  <td className={tdCls}>{g.owner}</td>
                  <td className={tdCls}>{when(g.last_used_at)}</td>
                  <td className="py-2 text-right">
                    <button type="button" className={dangerBtn} disabled={revoke.isPending}
                      onClick={() => {
                        setRevokeError(null);
                        if (confirm(`Disconnect "${g.client_name}"? It loses access at once and has to be approved again.`))
                          revoke.mutate(g.id);
                      }}>
                      Revoke
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

// ── Agent activity ────────────────────────────────────────────────────────────

/** The outcome of an undo, shown under its change set. */
type UndoOutcome =
  | { kind: "done"; restored: string[]; notes: string[] }
  | { kind: "conflict"; message: string; conflicts: string[] }
  | { kind: "partial"; message: string; restored: string[]; notRestored: string[] }
  | { kind: "error"; message: string };

function undoOutcome(e: unknown): UndoOutcome {
  if (e instanceof ApiError && e.status === 409) {
    const b = e.body as UndoConflictBody;
    return { kind: "conflict", message: e.message, conflicts: b.conflicts ?? [] };
  }
  if (e instanceof ApiError && e.status === 502) {
    const b = e.body as UndoPartialBody;
    return { kind: "partial", message: e.message, restored: b.restored ?? [], notRestored: b.not_restored ?? [] };
  }
  return { kind: "error", message: errorText(e) };
}

function ActivityCard() {
  const qc = useQueryClient();
  const [page, setPage] = useState(1);
  const { data, error, isLoading } = useQuery({
    queryKey: [...AGENT_CHANGE_SETS_KEY, page],
    queryFn: () => agentsApi.listChangeSets(page),
    placeholderData: keepPreviousData,
  });
  const [outcomes, setOutcomes] = useState<Record<string, UndoOutcome>>({});

  const undo = useMutation({
    mutationFn: (id: string) => agentsApi.undoChangeSet(id),
    onSuccess: (res, id) =>
      setOutcomes((o) => ({ ...o, [id]: { kind: "done", restored: res.restored, notes: res.notes } })),
    onError: (e, id) => setOutcomes((o) => ({ ...o, [id]: undoOutcome(e) })),
    // A partial undo still recorded an undo set: refresh in every case.
    onSettled: () => qc.invalidateQueries({ queryKey: AGENT_CHANGE_SETS_KEY }),
  });

  const pages = data ? Math.max(1, Math.ceil(data.total / data.limit)) : 1;

  return (
    <section className={cardCls}>
      <h2 className="text-lg font-semibold">Agent activity</h2>
      <p className="text-sm text-(--color-muted)">
        Each change set groups the changes an agent made for one request. Undo puts everything
        it touched back as it was; it is refused if any of it was changed since.
      </p>
      {isLoading && <p className="text-sm text-(--color-muted)">Loading…</p>}
      {error && <Alert>{errorText(error)}</Alert>}
      {data && data.items.length === 0 && (
        <p className="text-sm text-(--color-muted)">No agent changes yet.</p>
      )}
      {data && data.items.length > 0 && (
        <ul className="divide-y divide-(--color-border)">
          {data.items.map((cs) => (
            <ChangeSetRow key={cs.id} cs={cs} outcome={outcomes[cs.id]}
              busy={undo.isPending && undo.variables === cs.id}
              disabled={undo.isPending}
              onUndo={() => {
                const open = cs.status === "open" ? " The agent may still be working on it; undo closes it." : "";
                if (confirm(`Undo "${cs.label}"?${open}`)) {
                  setOutcomes(({ [cs.id]: _, ...rest }) => rest);
                  undo.mutate(cs.id);
                }
              }} />
          ))}
        </ul>
      )}
      {data && pages > 1 && (
        <div className="flex items-center gap-3 text-sm">
          <button type="button" className={secondaryBtn} disabled={page <= 1}
            onClick={() => setPage((p) => p - 1)}>Previous</button>
          <span className="text-(--color-muted)">Page {page} of {pages}</span>
          <button type="button" className={secondaryBtn} disabled={page >= pages}
            onClick={() => setPage((p) => p + 1)}>Next</button>
        </div>
      )}
      <RetentionForm />
    </section>
  );
}

function ChangeSetRow({ cs, outcome, busy, disabled, onUndo }: {
  cs: ChangeSet;
  outcome?: UndoOutcome;
  busy: boolean;
  disabled: boolean;
  onUndo: () => void;
}) {
  return (
    <li className="py-3 space-y-2">
      <div className="flex flex-wrap items-start gap-3">
        <div className="flex-1 min-w-0">
          <p className="font-medium text-sm break-words">{cs.label}</p>
          <p className="text-xs text-(--color-muted)">
            {cs.owner_label} · {new Date(cs.created_at).toLocaleString()} · {cs.entities}{" "}
            {cs.entities === 1 ? "item" : "items"}
            {cs.status === "open" && " · in progress"}
            {cs.kind === "undo" && cs.undoes && ` · undoes ${cs.undoes}`}
          </p>
        </div>
        {cs.undone_by ? (
          <span className="text-xs text-(--color-muted) py-1.5">Undone</span>
        ) : (
          <button type="button" className={secondaryBtn} disabled={disabled} onClick={onUndo}>
            {busy ? "Undoing…" : "Undo"}
          </button>
        )}
      </div>
      {outcome && <UndoOutcomeView outcome={outcome} />}
    </li>
  );
}

function RefList({ refs }: { refs: string[] }) {
  return (
    <ul className="list-disc pl-5 font-mono text-xs">
      {refs.map((r) => <li key={r}>{r}</li>)}
    </ul>
  );
}

function UndoOutcomeView({ outcome }: { outcome: UndoOutcome }) {
  switch (outcome.kind) {
    case "done":
      return (
        <div role="status" className="text-sm text-(--color-success) space-y-1">
          <p>Undone. Restored {outcome.restored.length} {outcome.restored.length === 1 ? "item" : "items"}; the site is rebuilding.</p>
          {outcome.notes.map((n) => <p key={n} className="text-xs text-(--color-muted)">{n}</p>)}
        </div>
      );
    case "conflict":
      return (
        <div role="alert" className="text-sm text-(--color-destructive) space-y-1">
          {outcome.conflicts.length > 0 ? (
            <>
              <p>Nothing was undone: these were changed since, or can't be restored:</p>
              <RefList refs={outcome.conflicts} />
              <p className="text-xs text-(--color-muted)">{outcome.message}</p>
            </>
          ) : (
            <p>{outcome.message}</p>
          )}
        </div>
      );
    case "partial":
      return (
        <div role="alert" className="text-sm text-(--color-destructive) space-y-1">
          <p>The undo stopped part-way: the shop service failed.</p>
          <p className="text-xs text-(--color-muted)">{outcome.message}</p>
          {outcome.restored.length > 0 && (<><p>Restored:</p><RefList refs={outcome.restored} /></>)}
          <p>Not restored:</p>
          <RefList refs={outcome.notRestored} />
        </div>
      );
    case "error":
      return <Alert>{outcome.message}</Alert>;
  }
}

function RetentionForm() {
  const qc = useQueryClient();
  const { data } = useQuery({
    queryKey: AGENT_SETTINGS_KEY,
    queryFn: agentsApi.getSettings,
  });
  const [days, setDays] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  useEffect(() => {
    if (data) setDays(String(data.retention_days));
  }, [data]);

  const save = useMutation({
    mutationFn: (n: number) => agentsApi.putSettings({ retention_days: n }),
    onSuccess: (s) => {
      qc.setQueryData(AGENT_SETTINGS_KEY, s);
      setSaved(true);
    },
    onError: (e) => setError(errorText(e)),
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setSaved(false);
    const n = Number(days);
    if (!Number.isInteger(n) || n < 1 || n > 3650) {
      setError("Enter a whole number of days from 1 to 3650.");
      return;
    }
    save.mutate(n);
  }

  return (
    <form onSubmit={submit} className="border-t border-(--color-border) pt-4 space-y-2">
      <label className={labelCls} htmlFor="retention-days">Keep agent activity for (days)</label>
      <div className="flex items-center gap-2">
        <input id="retention-days" type="number" min={1} max={3650} required value={days}
          onChange={(e) => { setDays(e.target.value); setSaved(false); }}
          className={`${inputCls} max-w-32`} />
        <button type="submit" className={secondaryBtn} disabled={save.isPending || !data}>
          {save.isPending ? "Saving…" : "Save"}
        </button>
        {saved && <span role="status" className="text-sm text-(--color-success)">Saved</span>}
      </div>
      <p className="text-xs text-(--color-muted)">
        Older change sets are deleted and can no longer be undone.
      </p>
      {error && <Alert>{error}</Alert>}
    </form>
  );
}
