import { useState } from "react";

/** Small inline prompt for naming a saved pattern. Empty name disables Save. */
export function SavePatternForm({
  initialName,
  onSave,
  onCancel,
  className = "",
}: {
  initialName: string;
  onSave: (name: string) => Promise<void>;
  onCancel: () => void;
  className?: string;
}) {
  const [name, setName] = useState(initialName);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const trimmed = name.trim();

  async function submit() {
    if (!trimmed || busy) return;
    setBusy(true);
    setError(null);
    try {
      await onSave(trimmed);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the pattern");
      setBusy(false);
    }
  }

  return (
    <div
      className={`space-y-1.5 ${className}`}
      onClick={(e) => e.stopPropagation()}
    >
      <input
        autoFocus
        type="text"
        value={name}
        placeholder="Pattern name"
        onChange={(e) => setName(e.target.value)}
        onFocus={(e) => e.currentTarget.select()}
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key === "Enter") void submit();
          else if (e.key === "Escape") onCancel();
        }}
        className="w-full px-2 py-1 text-xs rounded border border-(--color-border) bg-(--color-bg) text-(--color-text)"
      />
      <div className="flex gap-1.5">
        <button
          type="button"
          disabled={!trimmed || busy}
          onClick={() => void submit()}
          className="px-2 py-0.5 text-xs rounded bg-(--color-accent) text-white disabled:opacity-40"
        >
          Save
        </button>
        <button
          type="button"
          onClick={onCancel}
          className="px-2 py-0.5 text-xs rounded border border-(--color-border) text-(--color-text) bg-(--color-bg)"
        >
          Cancel
        </button>
      </div>
      {error && <p className="text-xs text-red-500">{error}</p>}
    </div>
  );
}
