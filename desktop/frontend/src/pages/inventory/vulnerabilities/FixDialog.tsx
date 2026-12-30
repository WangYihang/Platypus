import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { ChoiceGroup } from "@/components/ChoiceCard";
import FormDialog from "@/components/FormDialog";
import StateView from "@/components/StateView";
import { useT } from "@/i18n";
import { type Vulnerability, type VulnerableHost, checkPackageUpdates, listAllVulnerabilityHosts, listHosts } from "@/lib/api";
import { byText } from "@/lib/byName";
import { hostName } from "@/lib/hostName";
import { packageVersion } from "@/lib/packageVersion";
import { qk } from "@/lib/queryKeys";
import BulkStartDialog from "@/pages/fleet/bulk/BulkStartDialog";

interface Props {
    projectID: string;
    vulnerability: Pick<Vulnerability, "id" | "package">;
    /** Only this host. */
    hostID?: string;
    tag?: string;
    onClose: () => void;
}

/** Whether a new version can help: also with Ubuntu Pro, which the check finds out, and where only the restart is missing. */
const canFix = (h: VulnerableHost) => !!(h.fixed || h.pro || h.waits);

// FixDialog begins with a check on the hosts that have a vulnerability, whose
// page offers the install (#700).
export default function FixDialog({ projectID, vulnerability: { id, package: pkg }, hostID, tag, onClose }: Props) {
    const t = useT();
    const [which, setWhich] = useState("package");
    const of = { vulnerability: id, package: pkg, tag };
    const { data, error, refetch } = useQuery({
        queryKey: qk.vulnerabilities(projectID, { fix: of, hostID }),
        queryFn: async () => {
            const [found, hosts] = await Promise.all([listAllVulnerabilityHosts(projectID, of), listHosts(projectID)]);
            return { found: new Map(found.filter(canFix).map((h) => [h.host_id, h])), hosts };
        },
        gcTime: 0,
    });
    const hosts = useMemo(
        () => data?.hosts.filter((h) => data.found.has(h.id) && (!hostID || h.id === hostID)).sort((a, b) => byText(hostName(a), hostName(b))),
        [data, hostID],
    );
    const title = t("tasks:title.installFix", { id });
    if (!data || !hosts) {
        return (
            <FormDialog open onOpenChange={(open) => !open && onClose()} title={title} submitLabel={t("hosts:bulk.updates.menu")} submitDisabled wide onSubmit={() => undefined}>
                <StateView state="loading" error={error} onRetry={refetch} />
            </FormDialog>
        );
    }
    return (
        <BulkStartDialog
            projectID={projectID}
            hosts={hosts}
            selector=""
            open
            onOpenChange={(open) => !open && onClose()}
            title={() => title}
            submit={(count) => t("hosts:bulk.updates.submit", { count })}
            description={t("vulnerabilities:fix.how")}
            lookOnly={t("common:lookOnly.updates")}
            about={(h) => packageVersion(data.found.get(h.id)?.installed)}
            start={(agentIDs) =>
                checkPackageUpdates(projectID, { agent_ids: agentIDs, vulnerability: id, packages: [pkg], security_only: which === "security", selector: tag && `tag:${tag}` })
            }
            data-testid="fix-dialog"
        >
            <ChoiceGroup
                label={t("hosts:bulk.updates.which")}
                value={which}
                onChange={setWhich}
                className="sm:grid-cols-2"
                choices={[
                    { value: "package", title: t("vulnerabilities:fix.package", { package: pkg }), children: t("vulnerabilities:fix.packageHint") },
                    { value: "security", title: t("vulnerabilities:fix.security"), children: t("vulnerabilities:fix.securityHint") },
                ]}
            />
        </BulkStartDialog>
    );
}
