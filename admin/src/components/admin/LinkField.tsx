import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { adminApi, ApiError } from "../../api/client";
import {
  linkKindLabel,
  parseLinkRef,
  titleFor,
  uploadFilename,
} from "../../utils/linkRefs";
import { LinkPickerModal } from "./LinkPickerModal";

/** What a link value shows as a chip: "Page: About us", "File: menu.pdf". */
interface LinkLabel {
  text: string;
  missing: boolean;
}

/**
 * The chip label of a reference or /uploads link (null for any other value),
 * looked up in the active language.
 */
export function useLinkLabel(value: string, lang: string, defaultLang: string): LinkLabel | null {
  const ref = parseLinkRef(value);
  const file = ref ? null : uploadFilename(value);
  const target = useQuery({
    queryKey: ["admin", "link-target", ref?.kind, ref?.id],
    queryFn: async () => {
      if (!ref) return null;
      try {
        const item =
          ref.kind === "page"
            ? await adminApi.getPage(ref.id)
            : ref.kind === "article"
              ? await adminApi.getArticle(ref.id)
              : await adminApi.getProduct(ref.id);
        return item.translations;
      } catch (e) {
        if (e instanceof ApiError && e.status === 404) return null;
        throw e;
      }
    },
    enabled: !!ref,
    staleTime: 30_000,
    retry: false,
  });
  const media = useQuery({
    queryKey: ["admin", "media", "by-filename", file],
    queryFn: () => adminApi.listMedia(1, file ?? ""),
    enabled: !!file,
    staleTime: 30_000,
  });
  if (ref) {
    const kind = linkKindLabel(ref.kind);
    if (target.isLoading) return { text: `${kind} #${ref.id}…`, missing: false };
    if (target.isError) return { text: `${kind} #${ref.id}${ref.fragment}`, missing: false };
    if (!target.data) return { text: `Missing ${kind.toLowerCase()} #${ref.id}`, missing: true };
    const title = titleFor(target.data, lang, defaultLang) || `#${ref.id}`;
    return { text: `${kind}: ${title}${ref.fragment ? ` ${ref.fragment}` : ""}`, missing: false };
  }
  if (file) {
    const found = media.data?.items.find((m) => m.filename === file);
    return { text: `File: ${found?.original_name || file}`, missing: false };
  }
  return null;
}

interface LinkFieldProps {
  value: string;
  onChange: (value: string) => void;
  /** Shown when empty, e.g. the shared value a language override falls back to. */
  placeholder?: string;
  /** Language the chip's title is shown in; defaults to the site's default language. */
  lang?: string;
  /** Extra classes for the row (width in tight layouts). */
  className?: string;
  /** Classes for the text input. */
  inputClassName?: string;
  "aria-label"?: string;
}

const defaultInput =
  "w-full min-w-0 px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono focus:outline-none focus:ring-2 focus:ring-(--color-accent)";
const smallButton =
  "shrink-0 px-2 py-1.5 text-xs border border-(--color-border) rounded hover:bg-(--color-bg-surface) transition-colors";

/**
 * A link input: a URL typed as text, or a page, article, product or file
 * picked with "Pick…". A picked page, article or product is stored as a
 * reference (folio:page/3) that the site resolves per language and shown as
 * a chip ("Page: About us"); a picked file as its /uploads URL ("File: …").
 */
export function LinkField({
  value,
  onChange,
  placeholder,
  lang,
  className = "",
  inputClassName = defaultInput,
  "aria-label": ariaLabel,
}: LinkFieldProps) {
  const [picking, setPicking] = useState(false);
  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const defaultLang = languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";
  const showLang = lang || defaultLang;
  const chip = useLinkLabel(value, showLang, defaultLang);
  const shared = useLinkLabel(value ? "" : (placeholder ?? ""), showLang, defaultLang);

  return (
    <div className={`flex items-center gap-1.5 min-w-0 ${className}`}>
      {chip ? (
        <span
          title={value}
          className={`flex-1 min-w-0 truncate px-2 py-1.5 border rounded text-sm ${
            chip.missing
              ? "border-(--color-warning) text-(--color-warning)"
              : "border-(--color-border) bg-(--color-bg-surface)"
          }`}
        >
          {chip.text}
        </span>
      ) : (
        <input
          type="text"
          value={value}
          aria-label={ariaLabel}
          onChange={(e) => onChange(e.target.value)}
          placeholder={shared ? shared.text : placeholder}
          className={inputClassName}
        />
      )}
      <button
        type="button"
        onClick={() => setPicking(true)}
        className={smallButton}
        title="Link to a page, article, product or file"
      >
        {chip ? "Change" : "Pick…"}
      </button>
      {chip && (
        <button
          type="button"
          onClick={() => onChange("")}
          className={`${smallButton} text-(--color-muted)`}
          aria-label="Clear link"
          title="Clear link"
        >
          ×
        </button>
      )}
      {picking && (
        <LinkPickerModal
          lang={showLang}
          defaultLang={defaultLang}
          onPick={(v) => {
            onChange(v);
            setPicking(false);
          }}
          onClose={() => setPicking(false)}
        />
      )}
    </div>
  );
}
