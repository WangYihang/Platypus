import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ServerCog } from "lucide-react";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { type TextKey, useT } from "@/i18n";
import { projectHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostServices } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { NotCovered } from "../shared/AuditFindings";
import CollectNow from "../shared/CollectNow";
import CollectionStatus, { useInventoryStatus } from "../shared/CollectionStatus";
import FailedServices from "./FailedServices";
import { SystemdServices } from "./Services";

/** Why nothing is known, by the code that precedes the server's error. */
const UNAVAILABLE: Record<string, TextKey> = {
    not_available: "services:unavailable.not_available",
    plugin_too_old: "services:unavailable.plugin_too_old",
};

// ServicesView is which services of a Linux host failed or keep restarting,
// as the server stored it (#583), and all of them, read from the host now.
export default function ServicesView(props: PluginUIProps) {
    const t = useT();
    const { live } = useHostContext();
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <Section title={t("services:title")} aside={t("services:about")}>
                <Stored {...props} />
            </Section>
            <Section title={t("services:all")}>
                {live ? (
                    <SystemdServices {...props} />
                ) : (
                    <StateView state="empty" title={t("services:offline")} description={t("services:offlineHint")} />
                )}
            </Section>
        </div>
    );
}

function Stored(props: PluginUIProps) {
    const { projectID, hostID, active } = props;
    const t = useT();
    const queryClient = useQueryClient();
    const { slug } = useCurrentProject();
    const queryKey = qk.hostServices(projectID, hostID);
    const query = useQuery({ queryKey, queryFn: () => hostServices.get(projectID, hostID), enabled: active });
    const { data: status } = useInventoryStatus(projectID, hostID, active);
    const code = status?.kinds.find((k) => k.kind === "services")?.last_error?.split(":")[0] ?? "";
    const unavailable = UNAVAILABLE[code];
    const audit = query.data;
    if (!audit) return <StateView state="loading" error={query.error} onRetry={query.refetch} />;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <Toolbar
                actions={
                    <CollectNow
                        projectID={projectID}
                        hostID={hostID}
                        read="services"
                        label={t("services:collect")}
                        collect={() => hostServices.refresh(projectID, hostID)}
                        reload={() => {
                            void queryClient.invalidateQueries({ queryKey });
                            void queryClient.invalidateQueries({ queryKey: qk.problems(projectID) });
                        }}
                        said={({ items }) => t("services:collected", { count: items })}
                    />
                }
            >
                {!unavailable && (
                    <CollectionStatus projectID={projectID} hostID={hostID} kind="services" active={active} hideWarnings={audit.collected} />
                )}
            </Toolbar>
            {unavailable && <Alert>{t(unavailable)}</Alert>}
            <InlineError error={query.error} onRetry={query.refetch} />
            <NotCovered notes={audit.incomplete_reasons ?? []} />
            {audit.collected ? (
                <>
                    <FailedServices {...props} audit={audit} />
                    <p className="text-xs text-text-secondary">
                        {t("services:missed")}{" "}
                        {audit.findings.length > 0 && (
                            <Link to={projectHref(slug, `inventory/problems?host_id=${hostID}`)} className="underline underline-offset-2">
                                {t("services:problems")}
                            </Link>
                        )}
                    </p>
                </>
            ) : (
                !unavailable && (
                    <StateView state="empty" icon={<ServerCog />} title={t("services:notYet")} description={t("services:notYetWhy")} />
                )
            )}
        </div>
    );
}
