import { request } from "./client";

// Settings → Agents: connection details, personal API tokens, OAuth grants
// (connected apps) and agent change sets with undo.

export const AGENT_SCOPES = [
  "content",
  "design",
  "settings",
  "code",
  "catalog",
  "booking",
] as const;
export type AgentScope = (typeof AGENT_SCOPES)[number];

/** What each scope lets an agent change, in plain language. */
export const AGENT_SCOPE_HELP: Record<AgentScope, string> = {
  content: "Pages, articles, media uploads, UI strings",
  design: "Theme, header, footer and layout blocks, navigation, block patterns",
  settings: "Site settings (except the URL), languages, shop settings, robots.txt",
  code: "Custom CSS, JS and HTML on every page",
  catalog: "Products, categories, staff",
  booking: "Calendars, availability, booking settings",
};

export interface AgentConnection {
  /** Empty when the site URL is not configured (oauth_ready false). */
  mcp_url: string;
  canonical_url: string;
  /** "env" when SITE_URL pins it, else the site URL setting. */
  source: string;
  oauth_ready: boolean;
  site_url_note: string;
}

export interface AgentToken {
  id: number;
  name: string;
  scopes: AgentScope[];
  owner: string;
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
}

/** The create response: the only time the plaintext token is returned. */
export interface CreatedAgentToken extends AgentToken {
  token: string;
}

export interface AgentGrant {
  id: number;
  client_id: string;
  client_name: string;
  scopes: AgentScope[];
  owner: string;
  created_at: string;
  last_used_at: string | null;
}

export interface ChangeSet {
  id: string;
  label: string;
  /** The token's name, the connected app's name, or the admin's username. */
  owner_label: string;
  kind: "agent" | "undo";
  status: "open" | "closed";
  created_at: string;
  last_write_at: string;
  /** How many entities the set touched. */
  entities: number;
  /** The id of the set that undid this one, or "". */
  undone_by: string;
  /** For an undo set, the id of the set it undid, or "". */
  undoes: string;
}

export interface PaginatedChangeSets {
  items: ChangeSet[];
  total: number;
  page: number;
  limit: number;
}

export interface UndoResult {
  undo_change_set_id: string;
  /** Entities restored, as "type:key" (e.g. "page:3"). */
  restored: string[];
  notes: string[];
  build_id: number;
}

/** 409 body: the entities changed since the set, as "type:key". */
export interface UndoConflictBody {
  error: string;
  conflicts?: string[];
}

/** 502 undo_partial body: what was and wasn't restored. */
export interface UndoPartialBody {
  error: string;
  restored: string[];
  not_restored: string[];
}

export interface AgentSettings {
  retention_days: number;
}

/** GET /admin/oauth/authorize-info: what the consent page shows. */
export interface OAuthAuthorizeInfo {
  client_name: string;
  /** host[:port] of the client's redirect_uri. */
  redirect_host: string;
  requested_scopes: AgentScope[];
}

/**
 * A rejected authorization request (400). `redirect_to` is present only when
 * the client is trusted and may be sent the error; without it the client or
 * its redirect URI is unknown and the browser must stay here.
 */
export interface OAuthErrorBody {
  error: string;
  error_description?: string;
  redirect_to?: string;
}

/** The OAuth query parameters the consent decision echoes back. */
const OAUTH_DECISION_PARAMS = [
  "client_id",
  "redirect_uri",
  "state",
  "code_challenge",
  "code_challenge_method",
  "scope",
  "resource",
] as const;

const auth = { auth: true } as const;

export const agentsApi = {
  getConnection: () => request<AgentConnection>("/admin/agents/connection", auth),

  listTokens: () => request<AgentToken[]>("/admin/agents/tokens", auth),
  createToken: (b: {
    name: string;
    scopes: AgentScope[];
    expires_in_days: 30 | 90 | 365 | null;
  }) =>
    request<CreatedAgentToken>("/admin/agents/tokens", {
      ...auth,
      method: "POST",
      body: JSON.stringify(b),
    }),
  revokeToken: (id: number) =>
    request<void>(`/admin/agents/tokens/${id}`, { ...auth, method: "DELETE" }),

  listGrants: () => request<AgentGrant[]>("/admin/agents/grants", auth),
  revokeGrant: (id: number) =>
    request<void>(`/admin/agents/grants/${id}`, { ...auth, method: "DELETE" }),

  listChangeSets: (page: number) =>
    request<PaginatedChangeSets>(`/admin/agents/change-sets?page=${page}`, auth),
  undoChangeSet: (id: string) =>
    request<UndoResult>(
      `/admin/agents/change-sets/${encodeURIComponent(id)}/undo`,
      { ...auth, method: "POST" },
    ),

  /** `search` is the consent page's query string, passed on unchanged. */
  oauthAuthorizeInfo: (search: string) =>
    request<OAuthAuthorizeInfo>(
      `/admin/oauth/authorize-info${search.startsWith("?") ? search : `?${search}`}`,
      auth,
    ),
  /** Approve (with the scopes kept) or deny; the answer is where to send the browser. */
  oauthDecide: (search: string, approve: boolean, scopes: AgentScope[]) => {
    const q = new URLSearchParams(search);
    const body: Record<string, unknown> = { approve, scopes };
    for (const p of OAUTH_DECISION_PARAMS) body[p] = q.get(p) ?? "";
    return request<{ redirect_to: string }>("/admin/oauth/authorize", {
      ...auth,
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  getSettings: () => request<AgentSettings>("/admin/agents/settings", auth),
  putSettings: (b: AgentSettings) =>
    request<AgentSettings>("/admin/agents/settings", {
      ...auth,
      method: "PUT",
      body: JSON.stringify(b),
    }),
};

export const AGENTS_KEY = ["admin", "agents"] as const;
export const AGENT_CONNECTION_KEY = [...AGENTS_KEY, "connection"] as const;
export const AGENT_TOKENS_KEY = [...AGENTS_KEY, "tokens"] as const;
export const AGENT_GRANTS_KEY = [...AGENTS_KEY, "grants"] as const;
export const AGENT_CHANGE_SETS_KEY = [...AGENTS_KEY, "change-sets"] as const;
export const AGENT_SETTINGS_KEY = [...AGENTS_KEY, "settings"] as const;
export const oauthAuthorizeInfoKey = (search: string) =>
  [...AGENTS_KEY, "oauth-authorize-info", search] as const;
