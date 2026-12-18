/**
 * Whether a block tree holds a visible block of `type` (a hidden block, or
 * one under a hidden parent, renders nothing and does not count).
 */
export function hasBlockType(blocks, type) {
  return (Array.isArray(blocks) ? blocks : []).some(
    (b) =>
      b &&
      b.visible !== false &&
      (b.type === type || hasBlockType(b.children, type)),
  );
}
