import {
    Boxes,
    HelpCircle,
    Laptop,
    Layers,
    type LucideIcon,
    Monitor,
    Server,
} from "lucide-react";

import Mono from "../../components/Mono";
import { compareVersions } from "./plugins/pluginVersions";
import { palette, space } from "../../layout/theme";
import { Badge } from "@/components/ui/badge";
import { t, type TextKey, useT } from "@/i18n";

// Small presentational helpers shared across the Host Info / Sessions
// surfaces. Co-located so adding a new pill / status mapping doesn't
// have to re-thread imports across each card file.

// ApprovalStatusPill renders the host's approval_status on the host
// detail KPI strip. Each status maps to a tone in the existing
// vocabulary so it visually clusters with other badges (online /
// offline / fingerprint fallback) on the same row.
export function ApprovalStatusPill({
    status,
}: {
    status: "pending" | "approved" | "rejected";
}) {
    const t = useT();
    if (status === "approved") {
        return <Badge tone="success">{t("common:approval.approved")}</Badge>;
    }
    if (status === "rejected") {
        return <Badge tone="danger">{t("common:approval.rejected")}</Badge>;
    }
    return <Badge tone="warning">{t("common:host.pending")}</Badge>;
}

// The version of the agent, and whether it is the current one. "—" when it is unknown.
// `latest` is empty when the server has no agents to compare with, `missingFor` names a
// platform without one.
export function BuildVersionValue({
    version,
    latest,
    missingFor,
}: {
    version: string | undefined;
    latest: string | undefined;
    missingFor?: string;
}) {
    const t = useT();
    if (!version) return <Dim>—</Dim>;
    const cmp = !latest ? "unknown" : compareVersions(version, latest) >= 0 ? "match" : "mismatch";
    return (
        <span style={{ display: "inline-flex", alignItems: "center", gap: space[2] }}>
            <Mono size="sm">{version}</Mono>
            {cmp === "match" && <Badge tone="success">{t("common:agentVersion.current")}</Badge>}
            {cmp === "mismatch" && missingFor && (
                <Badge>{t("common:agentVersion.missing", { latest: latest!, platform: missingFor })}</Badge>
            )}
            {cmp === "mismatch" && !missingFor && (
                <Badge tone="warning">{t("common:agentVersion.outdated", { latest: latest! })}</Badge>
            )}
        </span>
    );
}

const machineType = (label: TextKey, Icon: LucideIcon) => ({
    Icon,
    get label() {
        return t(label);
    },
});

// What a host is, by its machine_type.
export const MACHINE_TYPES: Record<string, { label: string; Icon: LucideIcon }> = {
    container: machineType("common:machineType.container", Boxes),
    vm: machineType("common:machineType.vm", Layers),
    bare_metal: machineType("common:machineType.bare_metal", Server),
    laptop: machineType("common:machineType.laptop", Laptop),
    desktop: machineType("common:machineType.desktop", Monitor),
    unknown: machineType("common:machineType.unknown", HelpCircle),
};

function Dim({ children }: { children: React.ReactNode }) {
    return <span style={{ color: palette.textSecondary }}>{children}</span>;
}
