/**
 * The upper-case extension of a file name ("PDF" for "menu.pdf"), shown on
 * media tiles that have no picture; "FILE" when there is none or it is
 * unusually long.
 */
export function fileExtensionLabel(filename: string): string {
  const dot = filename.lastIndexOf(".");
  const ext = dot > 0 ? filename.slice(dot + 1) : "";
  return ext && ext.length <= 5 ? ext.toUpperCase() : "FILE";
}
