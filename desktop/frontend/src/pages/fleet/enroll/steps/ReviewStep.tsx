import { Save } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";
import { font, palette, space } from "../../../../layout/theme";

import {
    UpsertEnrollmentPresetRequest,
    createEnrollmentPreset,
    updateEnrollmentPreset,
} from "../../../../lib/api";
import { humanizeError } from "../../../../lib/humanizeError";
import { Step } from "../steps";
import { useT } from "@/i18n";

interface Props {
    summary: Array<{ label: string; value: string; editStep: Step }>;
    onEdit: (step: Step) => void;
    // Preset save: identity + the snapshot of fields the operator just
    // walked through. editingPresetID is non-null when the operator
    // entered the wizard via "Edit preset" on the picker — in that
    // case we PUT the existing row instead of creating a new one.
    projectID: string;
    editingPresetID: string | null;
    presetSnapshot: UpsertEnrollmentPresetRequest;
    onSaved: (presetID: string) => void;
}

export default function ReviewStep({
    summary,
    onEdit,
    projectID,
    editingPresetID,
    presetSnapshot,
    onSaved,
}: Props) {
    const t = useT();
    return (
        <div className="space-y-3" data-testid="enroll-wizard-review">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:review.hint")}
            </div>
            <div className="space-y-2">
                {summary.map((item) => (
                    <div
                        key={item.label}
                        className="flex items-center justify-between rounded border border-border p-2"
                    >
                        <div style={{ fontSize: font.size.xs }}>
                            <div style={{ color: palette.textMuted }}>{item.label}</div>
                            <div style={{ color: palette.textPrimary }}>{item.value}</div>
                        </div>
                        <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => onEdit(item.editStep)}
                        >
                            {t("common:actions.edit")}
                        </Button>
                    </div>
                ))}
            </div>
            <SaveAsPreset
                projectID={projectID}
                editingPresetID={editingPresetID}
                snapshot={presetSnapshot}
                onSaved={onSaved}
            />
        </div>
    );
}

// SaveAsPreset is the inline name-input → POST/PUT control that lets
// the operator capture the current wizard state as a reusable preset.
// Folding the form into the Review step (rather than a side dialog)
// keeps the "I'm about to generate, also remember this for next time"
// flow inside one screen.
function SaveAsPreset({
    projectID,
    editingPresetID,
    snapshot,
    onSaved,
}: {
    projectID: string;
    editingPresetID: string | null;
    snapshot: UpsertEnrollmentPresetRequest;
    onSaved: (presetID: string) => void;
}) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const [name, setName] = useState("");
    const [saving, setSaving] = useState(false);

    if (!open) {
        return (
            <div style={{ display: "flex", justifyContent: "flex-end" }}>
                <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                        setName(snapshot.name || "");
                        setOpen(true);
                    }}
                    data-testid="enroll-wizard-save-preset"
                >
                    <Save className="size-3.5" />
                    {editingPresetID
                        ? t("enrollment:preset.update")
                        : t("enrollment:preset.saveAs")}
                </Button>
            </div>
        );
    }
    return (
        <div
            className="rounded border border-border"
            style={{ padding: space[3] }}
        >
            <div
                style={{
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                    marginBottom: 4,
                }}
            >
                {editingPresetID
                    ? t("enrollment:preset.updateHint")
                    : t("enrollment:preset.saveHint")}
            </div>
            <Input
                placeholder={t("enrollment:preset.name")}
                value={name}
                maxLength={NAME_MAX}
                onChange={(e) => setName(e.target.value)}
                disabled={saving}
                data-testid="enroll-wizard-preset-name"
            />
            <div
                style={{
                    display: "flex",
                    justifyContent: "flex-end",
                    gap: space[2],
                    marginTop: space[2],
                }}
            >
                <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => setOpen(false)}
                    disabled={saving}
                >
                    {t("common:actions.cancel")}
                </Button>
                <Button
                    size="sm"
                    disabled={!name.trim()}
                    loading={saving}
                    onClick={async () => {
                        setSaving(true);
                        try {
                            const body: UpsertEnrollmentPresetRequest = {
                                ...snapshot,
                                name: name.trim(),
                            };
                            const r = editingPresetID
                                ? await updateEnrollmentPreset(
                                      projectID,
                                      editingPresetID,
                                      body,
                                  )
                                : await createEnrollmentPreset(
                                      projectID,
                                      body,
                                  );
                            toast.success(
                                editingPresetID
                                    ? t("enrollment:preset.updated", { name: r.name })
                                    : t("enrollment:preset.saved", { name: r.name }),
                            );
                            onSaved(r.preset_id);
                            setOpen(false);
                        } catch (e) {
                            toast.error(
                                t("enrollment:preset.saveFailed", { error: humanizeError(e) }),
                            );
                        } finally {
                            setSaving(false);
                        }
                    }}
                    data-testid="enroll-wizard-preset-save-confirm"
                >
                    {editingPresetID ? t("enrollment:preset.updateDo") : t("common:actions.save")}
                </Button>
            </div>
        </div>
    );
}
