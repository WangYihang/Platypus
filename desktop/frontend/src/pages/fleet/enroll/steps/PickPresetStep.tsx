import { Pencil, Plus, Trash2, AlertTriangle } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import { font, palette, radius, space } from "../../../../layout/theme";
import { Button } from "@/components/ui/button";

import {
    EnrollmentPreset,
    deleteEnrollmentPreset,
} from "../../../../lib/api";
import { archLabel, osLabel } from "../../../enrollment/platforms";
import { humanizeError } from "../../../../lib/humanizeError";
import { duration } from "../../../../lib/time";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";

export type PresetsState =
    | { status: "loading" }
    | { status: "ready"; presets: EnrollmentPreset[] }
    | { status: "error"; message: string };

interface Props {
    projectID: string;
    state: PresetsState;
    liveServerEndpoint: string;
    onPick: (preset: EnrollmentPreset) => void;
    onStartBlank: () => void;
    onEdit: (preset: EnrollmentPreset) => void;
    onDeleted: (presetID: string) => void;
}

// The first step: the saved presets of the project, or a blank start. Editing one opens the
// wizard with its values, and the review saves it again.
export default function PickPresetStep({
    projectID,
    state,
    liveServerEndpoint,
    onPick,
    onStartBlank,
    onEdit,
    onDeleted,
}: Props) {
    const t = useT();
    const { slug } = useCurrentProject();
    if (state.status === "loading") {
        return (
            <div data-testid="enroll-wizard-pick-preset">
                <StateView state="loading" what={t("enrollment:preset.what")} />
            </div>
        );
    }
    if (state.status === "error") {
        return (
            <div
                data-testid="enroll-wizard-pick-preset"
                className="space-y-3"
            >
                <Alert tone="danger">
                    {t("enrollment:preset.loadFailed", { error: state.message })}
                </Alert>
                <Button
                    variant="outline"
                    size="sm"
                    onClick={onStartBlank}
                    data-testid="enroll-wizard-start-blank"
                >
                    {t("enrollment:preset.blankInstead")}
                </Button>
            </div>
        );
    }
    return (
        <div
            data-testid="enroll-wizard-pick-preset"
            className="space-y-3"
        >
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:preset.hint")}
            </div>
            {state.presets.length === 0 ? (
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        border: `1px dashed ${palette.border}`,
                        borderRadius: radius.md,
                        padding: space[3],
                    }}
                >
                    {t("enrollment:preset.none")}
                </div>
            ) : (
                <div
                    className="space-y-2"
                    role="list"
                    data-testid="enroll-wizard-preset-list"
                >
                    {state.presets.map((p) => (
                        <PresetCard
                            key={p.preset_id}
                            preset={p}
                            projectID={projectID}
                            liveServerEndpoint={liveServerEndpoint}
                            onPick={() => onPick(p)}
                            onEdit={() => onEdit(p)}
                            onDeleted={() => onDeleted(p.preset_id)}
                        />
                    ))}
                </div>
            )}
            <p className="text-xs text-text-muted">
                <Trans k="enrollment:wizard.image" parts={{ to: <Link to={`/projects/${slug}/hosts/enrollment/join-keys`} className="underline underline-offset-2" /> }} />
            </p>
            <div style={{ display: "flex", justifyContent: "flex-end" }}>
                <Button
                    variant="ghost"
                    size="sm"
                    onClick={onStartBlank}
                    data-testid="enroll-wizard-start-blank"
                >
                    <Plus className="size-3.5" /> {t("enrollment:preset.blank")}
                </Button>
            </div>
        </div>
    );
}

/** The server writes the note of the presets that it made in English
 *  (SystemPresetSpecs in internal/storage/enrollment_presets.go). */
const described = ({ is_seed, description = "", target_os, target_arch }: EnrollmentPreset) =>
    is_seed && description.startsWith("Default seed:") ? word("enrollment:seed", `${target_os}-${target_arch}`, description) : description;

function PresetCard({
    preset,
    projectID,
    liveServerEndpoint,
    onPick,
    onEdit,
    onDeleted,
}: {
    preset: EnrollmentPreset;
    projectID: string;
    liveServerEndpoint: string;
    onPick: () => void;
    onEdit: () => void;
    onDeleted: () => void;
}) {
    const t = useT();
    const [deleting, setDeleting] = useState(false);
    const stale =
        !!preset.server_endpoint &&
        !!liveServerEndpoint &&
        preset.server_endpoint !== liveServerEndpoint;
    const platformLabel = preset.target_os
        ? `${osLabel(preset.target_os)}${preset.target_arch ? ` · ${archLabel(preset.target_arch)}` : ""}`
        : t("enrollment:review.auto");
    const policyBits: string[] = [];
    if (preset.ttl_seconds) policyBits.push(t("enrollment:preset.ttl", { time: duration("s", preset.ttl_seconds) }));
    if (preset.max_uses) policyBits.push(t("enrollment:preset.uses", { n: preset.max_uses }));
    if (preset.pat_max_uses) policyBits.push(t("enrollment:preset.tokenUses", { n: preset.pat_max_uses }));
    policyBits.push(preset.auto_approve ? t("enrollment:preset.autoApprove") : t("enrollment:preset.manual"));
    if (preset.plugin_specs && preset.plugin_specs.length > 0) {
        policyBits.push(t("enrollment:preset.plugins", { count: preset.plugin_specs.length }));
    }
    return (
        <div
            role="listitem"
            data-testid={`enroll-wizard-preset-${preset.preset_id}`}
            className="rounded-lg border border-border"
            style={{ padding: space[3] }}
        >
            <div
                style={{
                    display: "flex",
                    alignItems: "flex-start",
                    justifyContent: "space-between",
                    gap: space[2],
                }}
            >
                <div style={{ minWidth: 0, flex: 1 }}>
                    <div
                        style={{
                            display: "flex",
                            alignItems: "baseline",
                            gap: 6,
                            fontSize: font.size.sm,
                            color: palette.textPrimary,
                            fontWeight: 600,
                        }}
                    >
                        <span>{preset.name}</span>
                        {preset.is_seed && <Badge>{t("enrollment:preset.system")}</Badge>}
                    </div>
                    <div
                        style={{
                            fontSize: font.size.xs,
                            color: palette.textMuted,
                            marginTop: 2,
                        }}
                    >
                        {platformLabel} · {policyBits.join(" · ")}
                    </div>
                    {preset.description && (
                        <div
                            style={{
                                fontSize: font.size.xs,
                                color: palette.textSecondary,
                                marginTop: 2,
                            }}
                        >
                            {described(preset)}
                        </div>
                    )}
                    {stale && (
                        <div
                            style={{
                                fontSize: font.size.xs,
                                color: palette.warning,
                                marginTop: 4,
                                display: "inline-flex",
                                alignItems: "center",
                                gap: 4,
                            }}
                        >
                            <AlertTriangle className="size-3" />
                            {t("enrollment:preset.stale", { saved: preset.server_endpoint ?? "", current: liveServerEndpoint })}
                        </div>
                    )}
                </div>
                <div style={{ display: "flex", gap: space[1], flexShrink: 0 }}>
                    <Button
                        size="sm"
                        onClick={onPick}
                        data-testid={`enroll-wizard-preset-pick-${preset.preset_id}`}
                    >
                        {t("enrollment:preset.use")}
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        onClick={onEdit}
                        title={t("enrollment:preset.edit")}
                        aria-label={t("enrollment:preset.editNamed", { name: preset.name })}
                        data-testid={`enroll-wizard-preset-edit-${preset.preset_id}`}
                    >
                        <Pencil className="size-3.5" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        loading={deleting}
                        onClick={async () => {
                            setDeleting(true);
                            try {
                                await deleteEnrollmentPreset(
                                    projectID,
                                    preset.preset_id,
                                );
                                onDeleted();
                            } catch (e) {
                                toast.error(
                                    t("enrollment:preset.deleteFailed", { error: humanizeError(e) }),
                                );
                            } finally {
                                setDeleting(false);
                            }
                        }}
                        title={t("enrollment:preset.delete")}
                        aria-label={t("enrollment:preset.deleteNamed", { name: preset.name })}
                        data-testid={`enroll-wizard-preset-delete-${preset.preset_id}`}
                    >
                        <Trash2 className="size-3.5" />
                    </Button>
                </div>
            </div>
        </div>
    );
}
