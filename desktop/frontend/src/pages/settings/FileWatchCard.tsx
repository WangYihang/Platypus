import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, X } from "lucide-react";
import { toast } from "sonner";

import Card from "@/components/Card";
import CheckboxLabel from "@/components/CheckboxLabel";
import IconButton from "@/components/IconButton";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import { useUnsaved } from "@/components/unsaved";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type FileWatch, type FileWatchEntry, type Severity, getFileWatch, setFileWatch } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { toggled } from "@/lib/useTableState";
import { useT, word } from "@/i18n";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low", "info"];

// FileWatchCard is which files of the project's hosts are watched for
// changes (#466): paths of its own, and which of the defaults are left out.
export default function FileWatchCard({ projectID }: { projectID: string }) {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.fileWatch(projectID), queryFn: () => getFileWatch(projectID) });
    if (!data) return <Card header={t("settings:watch.title")}>{error ? <InlineError error={error} onRetry={refetch} /> : null}</Card>;
    // Keyed so a saved list resets the form.
    return <WatchForm key={data.updated_at_unix ?? 0} projectID={projectID} watch={data} />;
}

function WatchForm({ projectID, watch }: { projectID: string; watch: FileWatch }) {
    const t = useT();
    const queryClient = useQueryClient();
    const [entries, setEntries] = useState<readonly FileWatchEntry[]>(watch.entries);
    const [disabled, setDisabled] = useState<readonly string[]>(watch.disabled);
    const [saving, setSaving] = useState(false);
    useUnsaved(entries !== watch.entries || disabled !== watch.disabled);
    const change = (i: number, to: Partial<FileWatchEntry>) => setEntries(entries.map((e, j) => (i === j ? { ...e, ...to } : e)));

    const save = async () => {
        setSaving(true);
        try {
            const kept = entries.map((e) => ({ ...e, path: e.path.trim() })).filter((e) => e.path);
            queryClient.setQueryData(qk.fileWatch(projectID), await setFileWatch(projectID, { entries: kept, disabled: [...disabled] }));
            toast.success(t("settings:watch.saved"));
        } catch (e) {
            toast.error(t("settings:watch.error", { error: humanizeError(e) }));
        } finally {
            setSaving(false);
        }
    };

    return (
        <Card
            header={t("settings:watch.title")}
            actions={
                <Button type="button" size="sm" onClick={() => void save()} loading={saving}>
                    {t("common:actions.save")}
                </Button>
            }
            footer={t("settings:watch.footer")}
        >
            <div className="grid gap-4">
                <fieldset className="grid gap-2" disabled={saving}>
                    <legend className="mb-1 text-xs text-text-muted">
                        {t("settings:watch.paths")}
                    </legend>
                    {entries.map((e, i) => (
                        <div key={i} className="flex flex-wrap items-center gap-2">
                            <Input
                                aria-label={t("settings:watch.path", { n: i + 1 })}
                                className="h-8 min-w-0 flex-1 basis-60 font-mono text-xs"
                                placeholder="/srv/app/config/*.yml"
                                value={e.path}
                                onChange={(ev) => change(i, { path: ev.target.value })}
                            />
                            <OptionSelect
                                aria-label={t("settings:watch.severityOf", { n: i + 1 })}
                                size="sm"
                                value={e.severity}
                                options={SEVERITIES.map((s) => ({ value: s, label: t(`settings:watch.severity.${s}`) }))}
                                onChange={(s) => change(i, { severity: s as Severity })}
                            />
                            <CheckboxLabel checked={!!e.owner_only} onChange={(on) => change(i, { owner_only: on })}>
                                {t("settings:watch.ownerOnly")}
                            </CheckboxLabel>
                            <IconButton
                                label={t("settings:watch.remove", { n: i + 1 })}
                                icon={<X />}
                                onClick={() => setEntries(entries.filter((_, j) => j !== i))}
                            />
                        </div>
                    ))}
                    <div>
                        <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={entries.length >= watch.max_entries}
                            onClick={() => setEntries([...entries, { path: "", severity: "high" }])}
                        >
                            <Plus />
                            {t("settings:watch.add")}
                        </Button>
                    </div>
                </fieldset>
                <fieldset className="grid gap-1" disabled={saving}>
                    <legend className="mb-1 text-xs text-text-muted">{t("settings:watch.defaults")}</legend>
                    <div className="grid max-h-72 gap-1 overflow-y-auto">
                        {watch.defaults.map((d) => (
                            <CheckboxLabel
                                key={d.path}
                                checked={!disabled.includes(d.path)}
                                onChange={() => setDisabled(toggled(disabled, d.path))}
                            >
                                <span className="font-mono text-xs wrap-anywhere">{d.path}</span>
                                <span className="text-xs text-text-muted">{word("settings:watch.severity", d.severity)}</span>
                            </CheckboxLabel>
                        ))}
                    </div>
                </fieldset>
            </div>
        </Card>
    );
}
