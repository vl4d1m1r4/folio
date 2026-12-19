/**
 * Where to go after signing in: the `redirect` value when it is an admin
 * path on this origin ("/admin", "/admin/…", "/admin?…", "/admin#…"), else
 * "/admin". It carries the full OAuth consent query through login and 2FA,
 * so it must never become an open redirect.
 */
export function adminRedirectTarget(redirect: string | null): string {
  if (!redirect || !/^\/admin(?:[/?#]|$)/.test(redirect)) return "/admin";
  // Backslashes and control characters can turn a path into another origin.
  if (/[\\\u0000-\u001f\u007f]/.test(redirect)) return "/admin";
  return redirect;
}
