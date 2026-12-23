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

// BuildVersionValue renders the host's running agent build_version
// alongside an outdated/up-to-date indicator. Four visual states:
//
//   1. "—"        host hasn't reported a build_version yet (pre-
//                  versioning agent or not enrolled)
//   2. "1.6.0" + green "up to date" — host matches manifest head
//   3. "1.5.1" + amber "outdated · latest 1.6.0" — host trails
//   4. "1.5.1" + "no agent 1.6.0 for linux/mips" — there is none for
//      the platform `missingFor`
//
// `latest` is the current channel head from /v1/install/platforms;
// when it's empty (no manifest published, distributor disabled) we
// can't compare and just render the version with no pill.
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
    const cmp = !latest ? "unknown" : version === latest ? "match" : "mismatch";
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
