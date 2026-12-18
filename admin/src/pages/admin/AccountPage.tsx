import { useEffect, useRef, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { Account, TwoFactorSetup } from "../../api/types";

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

const ACCOUNT_KEY = ["admin", "account"] as const;

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : "Something went wrong.";
}

export default function AccountPage() {
  const { data: account, isLoading, error } = useQuery({
    queryKey: ACCOUNT_KEY,
    queryFn: adminApi.getAccount,
  });

  if (isLoading) return <div className="p-6 text-(--color-muted)">Loading…</div>;
  if (!account) {
    return (
      <p role="alert" className="text-sm text-(--color-destructive)">
        {errorText(error)}
      </p>
    );
  }

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h1 className="text-2xl font-bold">Account</h1>
        <p className="text-sm text-(--color-muted)">
          Signed in as <span className="font-medium text-(--color-text)">{account.username}</span>
        </p>
      </div>
      <PasswordCard />
      <TwoFactorCard account={account} />
    </div>
  );
}

function PasswordCard() {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  const change = useMutation({
    mutationFn: () => adminApi.changePassword(current, next),
    gcTime: 0, // the passwords are its variables
    onSuccess: () => {
      setCurrent("");
      setNext("");
      setConfirm("");
      setDone(true);
    },
    onError: (e) => setError(errorText(e)),
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    setDone(false);
    setError(null);
    if (next !== confirm) {
      setError("The new passwords don't match.");
      return;
    }
    change.mutate();
  }

  return (
    <form onSubmit={submit} className={cardCls}>
      <h2 className="text-lg font-semibold">Password</h2>
      <div>
        <label className={labelCls} htmlFor="acct-current">Current password</label>
        <input id="acct-current" type="password" autoComplete="current-password" required
          value={current} onChange={(e) => setCurrent(e.target.value)} className={inputCls} />
      </div>
      <div>
        <label className={labelCls} htmlFor="acct-new">New password</label>
        <input id="acct-new" type="password" autoComplete="new-password" required minLength={10}
          aria-describedby="acct-new-help"
          value={next} onChange={(e) => setNext(e.target.value)} className={inputCls} />
        <p id="acct-new-help" className="text-xs text-(--color-muted) mt-1">At least 10 characters.</p>
      </div>
      <div>
        <label className={labelCls} htmlFor="acct-confirm">Confirm new password</label>
        <input id="acct-confirm" type="password" autoComplete="new-password" required minLength={10}
          value={confirm} onChange={(e) => setConfirm(e.target.value)} className={inputCls} />
      </div>
      {error && <p role="alert" className="text-sm text-(--color-destructive)">{error}</p>}
      {done && (
        <p role="status" className="text-sm text-(--color-success)">
          Password changed. Other devices have been signed out.
        </p>
      )}
      <button type="submit" disabled={change.isPending} className={primaryBtn}>
        {change.isPending ? "Saving…" : "Change password"}
      </button>
    </form>
  );
}

type TwoFactorView =
  | { kind: "idle" }
  | { kind: "setup"; setup: TwoFactorSetup }
  | { kind: "codes"; codes: string[] }
  | { kind: "regenerate" }
  | { kind: "disable" };

function TwoFactorCard({ account }: { account: Account }) {
  const qc = useQueryClient();
  const [view, setView] = useState<TwoFactorView>({ kind: "idle" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const invalidate = () => qc.invalidateQueries({ queryKey: ACCOUNT_KEY });

  const setup = useMutation({
    mutationFn: adminApi.setupTwoFactor,
    // The secret lives in component state only: drop the mutation once unobserved.
    gcTime: 0,
    onSuccess: (s) => setView({ kind: "setup", setup: s }),
    onError: (e) => setError(errorText(e)),
  });

  function go(v: TwoFactorView) {
    setError(null);
    setNotice(null);
    setView(v);
  }

  return (
    <section className={cardCls}>
      <h2 className="text-lg font-semibold">Two-factor authentication</h2>

      {view.kind === "codes" ? (
        <>
          {notice && <p role="status" className="text-sm text-(--color-success)">{notice}</p>}
          <RecoveryCodes codes={view.codes} onDone={() => go({ kind: "idle" })} />
        </>
      ) : view.kind === "setup" ? (
        <SetupForm
          setup={view.setup}
          onEnabled={(codes) => {
            invalidate();
            go({ kind: "codes", codes });
            setNotice("Two-factor authentication is on. Other devices have been signed out.");
          }}
          onCancel={() => go({ kind: "idle" })}
        />
      ) : account.totp_enabled ? (
        <>
          <p className="text-sm">
            <span className="font-medium text-(--color-success)">On</span>
            {" · "}
            {account.recovery_codes_left} recovery{" "}
            {account.recovery_codes_left === 1 ? "code" : "codes"} left
          </p>
          {view.kind === "idle" && (
            <div className="flex flex-wrap gap-2">
              <button type="button" className={secondaryBtn} onClick={() => go({ kind: "regenerate" })}>
                Regenerate recovery codes
              </button>
              <button type="button" className={dangerBtn}
                onClick={() => go({ kind: "disable" })}>
                Turn off
              </button>
            </div>
          )}
          {view.kind === "regenerate" && (
            <ConfirmForm
              submitLabel="Regenerate recovery codes"
              action={adminApi.regenerateRecoveryCodes}
              onSuccess={(res) => {
                invalidate();
                go({ kind: "codes", codes: res.recovery_codes });
              }}
              onCancel={() => go({ kind: "idle" })}
            />
          )}
          {view.kind === "disable" && (
            <ConfirmForm
              submitLabel="Turn off"
              destructive
              action={adminApi.disableTwoFactor}
              onSuccess={() => {
                invalidate();
                go({ kind: "idle" });
                setNotice("Two-factor authentication is off. Other devices have been signed out.");
              }}
              onCancel={() => go({ kind: "idle" })}
            />
          )}
        </>
      ) : (
        <>
          <p className="text-sm text-(--color-muted)">
            Off. Turn it on to ask for a code from an authenticator app when you sign in.
          </p>
          {notice && <p role="status" className="text-sm text-(--color-success)">{notice}</p>}
          {error && <p role="alert" className="text-sm text-(--color-destructive)">{error}</p>}
          <button type="button" disabled={setup.isPending} className={primaryBtn}
            onClick={() => {
              setError(null);
              setNotice(null);
              setup.mutate();
            }}>
            {setup.isPending ? "Starting…" : "Turn on"}
          </button>
        </>
      )}
    </section>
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
    <button type="button" className={secondaryBtn}
      onClick={() => {
        // navigator.clipboard is missing outside secure contexts (plain-HTTP hosts).
        if (!navigator.clipboard) return show("failed");
        navigator.clipboard.writeText(text).then(() => show("copied"), () => show("failed"));
      }}>
      {state === "copied" ? "Copied" : state === "failed" ? "Copy failed" : label}
    </button>
  );
}

function SetupForm({ setup, onEnabled, onCancel }: {
  setup: TwoFactorSetup;
  onEnabled: (codes: string[]) => void;
  onCancel: () => void;
}) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const enable = useMutation({
    mutationFn: () => adminApi.enableTwoFactor(password, code.trim()),
    gcTime: 0, // recovery codes
    onSuccess: (res) => onEnabled(res.recovery_codes),
    onError: (e) => setError(errorText(e)),
  });

  return (
    <form className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        setError(null);
        enable.mutate();
      }}>
      <p className="text-sm text-(--color-muted)">
        Scan the QR code with your authenticator app, or enter the secret by hand. Then type the
        6-digit code it shows, with your password to confirm.
      </p>
      <img src={`data:image/png;base64,${setup.qr_png_base64}`} alt="QR code for your authenticator app"
        className="w-48 h-48 rounded border border-(--color-border)" />
      <div>
        <p className={labelCls}>Secret</p>
        <div className="flex items-center gap-2">
          <code data-testid="totp-secret" className="font-mono text-sm break-all px-2 py-1 rounded bg-(--color-bg) border border-(--color-border)">
            {setup.secret}
          </code>
          <CopyButton text={setup.secret} />
        </div>
      </div>
      <div>
        <label className={labelCls} htmlFor="acct-setup-code">Code</label>
        <input id="acct-setup-code" inputMode="numeric" autoComplete="one-time-code" required
          autoCapitalize="off" spellCheck={false}
          value={code} onChange={(e) => setCode(e.target.value)} className={`${inputCls} max-w-48`} />
      </div>
      <div>
        <label className={labelCls} htmlFor="acct-setup-password">Current password</label>
        <input id="acct-setup-password" type="password" autoComplete="current-password" required
          value={password} onChange={(e) => setPassword(e.target.value)} className={inputCls} />
      </div>
      {error && <p role="alert" className="text-sm text-(--color-destructive)">{error}</p>}
      <div className="flex gap-2">
        <button type="submit" disabled={enable.isPending} className={primaryBtn}>
          {enable.isPending ? "Checking…" : "Confirm"}
        </button>
        <button type="button" className={secondaryBtn} onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}

function ConfirmForm<T>({ submitLabel, destructive, action, onSuccess, onCancel }: {
  submitLabel: string;
  destructive?: boolean;
  action: (password: string, code: string) => Promise<T>;
  onSuccess: (res: T) => void;
  onCancel: () => void;
}) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const run = useMutation({
    mutationFn: () => action(password, code.trim()),
    gcTime: 0, // regenerated recovery codes
    onSuccess,
    onError: (e) => setError(errorText(e)),
  });

  return (
    <form className="space-y-4 border-t border-(--color-border) pt-4"
      onSubmit={(e) => {
        e.preventDefault();
        setError(null);
        run.mutate();
      }}>
      <div>
        <label className={labelCls} htmlFor="acct-confirm-password">Password</label>
        <input id="acct-confirm-password" type="password" autoComplete="current-password" required
          value={password} onChange={(e) => setPassword(e.target.value)} className={inputCls} />
      </div>
      <div>
        <label className={labelCls} htmlFor="acct-confirm-code">Authenticator or recovery code</label>
        <input id="acct-confirm-code" autoComplete="one-time-code" required
          value={code} onChange={(e) => setCode(e.target.value)} className={`${inputCls} max-w-64`} />
      </div>
      {error && <p role="alert" className="text-sm text-(--color-destructive)">{error}</p>}
      <div className="flex gap-2">
        <button type="submit" disabled={run.isPending}
          className={destructive
            ? "px-4 py-2 rounded text-sm border border-(--color-destructive) text-(--color-destructive) disabled:opacity-50"
            : primaryBtn}>
          {run.isPending ? "Checking…" : submitLabel}
        </button>
        <button type="button" className={secondaryBtn} onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}

function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const text = codes.join("\n") + "\n";
  function download() {
    const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "folio-recovery-codes.txt";
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 0);
  }
  return (
    <div className="space-y-4">
      <p role="status" className="rounded border border-(--color-warning) bg-(--color-warning)/10 px-4 py-3 text-sm text-(--color-text)">
        Store these somewhere safe. Each code works once. They won't be shown again.
      </p>
      <ul data-testid="recovery-codes"
        className="grid grid-cols-2 gap-2 font-mono text-sm p-3 rounded bg-(--color-bg) border border-(--color-border)">
        {codes.map((c) => <li key={c}>{c}</li>)}
      </ul>
      <div className="flex flex-wrap gap-2">
        <CopyButton text={text} />
        <button type="button" className={secondaryBtn} onClick={download}>Download</button>
        <button type="button" className={primaryBtn} onClick={onDone}>Done</button>
      </div>
    </div>
  );
}
