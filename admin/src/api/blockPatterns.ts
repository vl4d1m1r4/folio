import { useQuery, useQueryClient } from "@tanstack/react-query";
import { randomId } from "../utils/randomId";
import { adminApi } from "./client";
import type { BlockPattern, HomeBlock, PageBlock } from "./types";
import type { AnyBlock } from "../components/admin/wysiwyg/blockUtils";
import type { BuilderMode } from "../components/admin/wysiwyg/blockText";

/**
 * Saved patterns have their own query key on purpose: the builder pages reset
 * their editing state whenever ["admin","settings"] refetches, so pattern
 * mutations must never invalidate, refetch or set that key.
 */
export const BLOCK_PATTERNS_KEY = ["admin", "block-patterns"] as const;

export function useBlockPatterns(): {
  patterns: BlockPattern[];
  save(name: string, mode: BuilderMode, block: AnyBlock): Promise<void>;
  rename(id: string, name: string): Promise<void>;
  remove(id: string): Promise<void>;
} {
  const qc = useQueryClient();
  const { data } = useQuery({
    queryKey: BLOCK_PATTERNS_KEY,
    queryFn: async () => (await adminApi.getSettings()).block_patterns ?? [],
  });

  // Read the fresh list, change it, write it back without settings_updated_at.
  async function mutate(
    change: (list: BlockPattern[]) => BlockPattern[],
  ): Promise<void> {
    const fresh = (await adminApi.getSettings()).block_patterns ?? [];
    const block_patterns = change(fresh);
    await adminApi.saveSettings({ block_patterns });
    qc.setQueryData(BLOCK_PATTERNS_KEY, block_patterns);
  }

  return {
    patterns: data ?? [],
    save: (name, mode, block) =>
      mutate((list) => [
        ...list,
        {
          id: `pat-${randomId(12)}`,
          name,
          mode,
          created_at: new Date().toISOString(),
          block: JSON.parse(JSON.stringify(block)) as HomeBlock | PageBlock,
        },
      ]),
    rename: (id, name) =>
      mutate((list) => list.map((p) => (p.id === id ? { ...p, name } : p))),
    remove: (id) => mutate((list) => list.filter((p) => p.id !== id)),
  };
}
