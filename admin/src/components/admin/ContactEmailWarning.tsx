import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { adminApi } from "../../api/client";

/** The query key of GET /admin/contacts/email-status. */
export const CONTACT_EMAIL_STATUS_KEY = ["admin", "contacts", "email-status"];

/**
 * Warns when new contact form submissions won't be emailed: no email
 * provider, or no contact address. Renders nothing when all is set (or
 * while loading).
 */
export default function ContactEmailWarning({
  compact = false,
}: {
  compact?: boolean;
}) {
  const { data } = useQuery({
    queryKey: CONTACT_EMAIL_STATUS_KEY,
    queryFn: adminApi.contactEmailStatus,
  });
  if (!data || (data.configured && data.recipient_set)) return null;

  const box =
    "rounded border border-(--color-warning) bg-(--color-bg) text-(--color-text) " +
    (compact ? "p-3 text-xs space-y-1 mb-3" : "p-4 text-sm space-y-2 mb-6");
  const hint = "text-(--color-muted) " + (compact ? "" : "text-xs");

  return (
    <div role="status" className={box}>
      {!data.configured && (
        <>
          <p className="font-medium text-(--color-warning)">
            Email isn&rsquo;t configured, so new submissions are only saved
            here — no notification is sent.
          </p>
          <p className={hint}>
            Set <code>EMAIL_PROVIDER</code> (<code>msgraph</code> or{" "}
            <code>smtp</code>) and its credentials (
            <code>MS_GRAPH_TENANT_ID</code>, <code>MS_GRAPH_CLIENT_ID</code>,{" "}
            <code>MS_GRAPH_CLIENT_SECRET</code>, <code>MS_GRAPH_SENDER</code>,
            or <code>SMTP_HOST</code>, <code>SMTP_PORT</code>,{" "}
            <code>SMTP_USER</code>, <code>SMTP_PASS</code>,{" "}
            <code>SMTP_SENDER</code>) in the server environment, then restart.
          </p>
        </>
      )}
      {!data.recipient_set && (
        <p className="font-medium text-(--color-warning)">
          No contact address is set, so there is nobody to notify. Add one in{" "}
          <Link to="/admin/settings" className="underline">
            Settings → Email
          </Link>
          .
        </p>
      )}
    </div>
  );
}
