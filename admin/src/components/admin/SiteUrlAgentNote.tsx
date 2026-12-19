import { useQuery } from "@tanstack/react-query";
import {
  AGENT_CONNECTION_KEY,
  AGENT_GRANTS_KEY,
  agentsApi,
} from "../../api/agents";

/**
 * Shown under the site URL field: connected agent apps are bound to the site
 * URL, so changing it disconnects them unless SITE_URL pins it.
 */
export default function SiteUrlAgentNote() {
  const { data: grants } = useQuery({
    queryKey: AGENT_GRANTS_KEY,
    queryFn: agentsApi.listGrants,
  });
  const { data: connection } = useQuery({
    queryKey: AGENT_CONNECTION_KEY,
    queryFn: agentsApi.getConnection,
  });
  if (!grants?.length || !connection || connection.source === "env") return null;
  return (
    <p className="-mt-2 text-xs text-(--color-warning)">
      Changing the site URL disconnects connected agents unless SITE_URL pins it.
    </p>
  );
}
