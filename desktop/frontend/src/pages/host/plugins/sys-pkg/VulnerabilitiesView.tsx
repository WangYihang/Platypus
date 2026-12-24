import { useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { projectHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type HostVulnerabilityCheck, refreshHostVulnerabilities } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import VulnerabilityList from "@/pages/inventory/vulnerabilities/VulnerabilityList";

import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";

const ago = (unix = 0) => fromNow(new Date(unix * 1000));

// VulnerabilitiesView is what the packages of the host have (#603).
export default function VulnerabilitiesView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const queryClient = useQueryClient();
    const { slug } = useCurrentProject();
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <VulnerabilityList
                projectID={projectID}
                slug={slug}
                hostID={hostID}
                header={({ host, items }) => (
                    <>
                        <Toolbar
                            actions={
                                <CollectNow
                                    projectID={projectID}
                                    hostID={hostID}
                                    label={t("vulnerabilities:host.read")}
                                    collect={() => refreshHostVulnerabilities(projectID, hostID)}
                                    done={() => {
                                        void queryClient.invalidateQueries({ queryKey: qk.vulnerabilities(projectID) });
                                        return t("vulnerabilities:host.done");
                                    }}
                                />
                            }
                        >
                            <CollectionStatus projectID={projectID} hostID={hostID} kind="vulnerabilities" active={active} />
                        </Toolbar>
                        {/* Without rows the list says why. */}
                        {host && (host.state === "compared" || items.length > 0) && <Check host={host} />}
                    </>
                )}
            />
            <Link to={projectHref(slug, "inventory/vulnerabilities")} className="text-xs text-text-secondary underline underline-offset-2">
                {t("vulnerabilities:host.all")}
            </Link>
        </div>
    );
}

/** How the comparison went, and how much of the host it says something about. */
function Check({ host: { state, packages, unknown, compared_unix, list_unix } }: { host: HostVulnerabilityCheck }) {
    const t = useT();
    if (state !== "compared") {
        return (
            <Alert tone="warning" title={t(`vulnerabilities:host.state.${state}`)}>
                {t(`vulnerabilities:host.why.${state}`)}
            </Alert>
        );
    }
    return (
        <div className="text-sm text-text-secondary" data-testid="vulnerabilities-check">
            <p>{t("vulnerabilities:host.compared", { when: ago(compared_unix), list: ago(list_unix) })}</p>
            {unknown > 0 && <p>{t("vulnerabilities:coverage.unknown", { count: unknown, all: packages })}</p>}
        </div>
    );
}
