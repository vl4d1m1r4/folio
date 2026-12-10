/**
 * A random lowercase-hex id of `len` characters. Built on getRandomValues,
 * which (unlike crypto.randomUUID) also exists in insecure contexts such as
 * the admin served over plain http on a LAN address.
 */
export function randomId(len: number): string {
  const bytes = new Uint8Array(Math.ceil(len / 2));
  crypto.getRandomValues(bytes);
  let out = "";
  for (const b of bytes) out += b.toString(16).padStart(2, "0");
  return out.slice(0, len);
}
