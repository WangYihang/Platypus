import { useQuery } from "@tanstack/react-query";

import { getServerInfo } from "@/lib/api";
import { docsPath } from "@/lib/docsLinks";
import { qk } from "@/lib/queryKeys";
import { inDesktopApp } from "@/platform/desktop";

/** The release that the guides belong to, none for a development build. They are part of the
 *  web UI: in a browser of the version of the server, in the desktop app of its own. */
export function useGuidesVersion(): string | undefined {
    const { data } = useQuery({ queryKey: qk.serverInfo(), queryFn: getServerInfo, staleTime: Infinity });
    const version = inDesktopApp() ? __APP_VERSION__ : data?.version;
    return docsPath(version) === "docs" ? undefined : version;
}
