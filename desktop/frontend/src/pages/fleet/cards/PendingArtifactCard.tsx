import { useState } from "react";
import { Hourglass, Trash2 } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import Mono from "../../../components/Mono";
import { font, palette, radius, space } from "../../../layout/theme";
import { InstallArtifactListItem, revokeInstallArtifact } from "../../../lib/api";
import { fromNow } from "../../../lib/time";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import ConfirmDialog from "@/components/ConfirmDialog";

interface Props {
    projectID: string;
    artifact: InstallArtifactListItem;
    invalidationKey: readonly unknown[];
}

// PendingArtifactCard renders an issued-but-not-yet-consumed install
// artifact as a placeholder tile in the Fleet card grid. Visually
// it matches the standard HostCard's footprint so the grid lays out
// evenly, but the body is a "waiting for agent" message instead of
// hardware data — there *is* no hardware data yet.
//
// Once the agent dials back, the install artifact transitions to
// `consumed` (the API filters it out of `listInstallArtifacts(_,
// false)`) and a real Host appears. The grid auto-replaces the
// placeholder with a HostCard — no special transition logic needed
// because both lists are re-rendered on every poll cycle.
export default function PendingArtifactCard({
    projectID,
    artifact,
    invalidationKey,
}: Props) {
    const qc = useQueryClient();
    const [confirmRevoke, setConfirmRevoke] = useState(false);

    async function revoke() {
        await revokeInstallArtifact(projectID, artifact.download_id);
        toast.success("Install link revoked");
        void qc.invalidateQueries({ queryKey: invalidationKey });
    }

    const targetLabel =
        artifact.target_os || artifact.target_arch
            ? `${artifact.target_os || "any"}/${artifact.target_arch || "any"}`
            : "auto-detect";

    return (
        <div
            data-testid="fleet-pending-artifact"
            data-download-id={artifact.download_id}
            style={{
                border: `1px dashed ${palette.warning}`,
                borderRadius: radius.md,
                padding: `${space[4]} ${space[4]} ${space[3]}`,
                display: "flex",
                flexDirection: "column",
                gap: space[3],
                color: palette.textPrimary,
            }}
        >
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[2],
                    minWidth: 0,
                }}
            >
                <Hourglass
                    className="size-4 animate-pulse"
                    style={{ color: palette.warning, flexShrink: 0 }}
                />
                <span
                    style={{
                        fontWeight: 600,
                        fontSize: font.size.base,
                        flex: 1,
                        minWidth: 0,
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                    }}
                    title={artifact.pat_description || artifact.download_id}
                >
                    {artifact.pat_description || "Waiting for agent…"}
                </span>
                <Badge tone="warning">pending</Badge>
            </div>

            <div style={{ fontSize: font.size.xs, color: palette.textSecondary, lineHeight: 1.5 }}>
                <span style={{ color: palette.textMuted }}>
                    Install command issued — waiting for the agent to dial back.
                </span>
            </div>

            <div
                style={{
                    display: "grid",
                    gridTemplateColumns: "auto 1fr",
                    rowGap: 4,
                    columnGap: space[2],
                    fontSize: font.size.xs,
                    color: palette.textSecondary,
                }}
            >
                <span style={{ color: palette.textMuted }}>Target</span>
                <span>
                    <Mono>{targetLabel}</Mono>
                </span>
                <span style={{ color: palette.textMuted }}>Server</span>
                <span
                    style={{
                        whiteSpace: "nowrap",
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                    }}
                    title={artifact.server_endpoint}
                >
                    <Mono>{artifact.server_endpoint}</Mono>
                </span>
                <span style={{ color: palette.textMuted }}>Expires</span>
                <span>{fromNow(artifact.expires_at)}</span>
            </div>

            <div
                style={{
                    display: "flex",
                    justifyContent: "space-between",
                    alignItems: "center",
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                    borderTop: `1px solid ${palette.border}`,
                    paddingTop: space[2],
                }}
            >
                <Mono>{artifact.download_id}</Mono>
                <Button
                    variant="ghost"
                    size="icon-sm"
                    className="text-danger hover:text-danger"
                    aria-label="Revoke this install command"
                    onClick={() => setConfirmRevoke(true)}
                    data-testid="fleet-pending-artifact-revoke"
                    title="Revoke this install command"
                >
                    <Trash2 className="size-3.5" />
                </Button>
            </div>

            <ConfirmDialog
                open={confirmRevoke}
                onOpenChange={setConfirmRevoke}
                title="Revoke install link?"
                description="The curl command will stop working immediately. The host it was issued for has to be re-enrolled with a fresh install token to try again."
                confirmLabel="Revoke"
                destructive
                onConfirm={revoke}
            />
        </div>
    );
}
