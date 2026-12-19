/** IANA zone names for a select; falls back to a short list on old runtimes. */
export function timeZones(): string[] {
  const fn = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] })
    .supportedValuesOf;
  const list = fn ? fn("timeZone") : ["Europe/Skopje", "UTC"];
  return list.includes("Europe/Skopje") ? list : ["Europe/Skopje", ...list];
}
