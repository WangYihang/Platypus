import { type FormEvent, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { ScopeLines } from "@/components/CapabilityConfirmDialog";
import GatedButton from "@/components/GatedButton";
import InlineError from "@/components/InlineError";
import SchemaForm, { type JSONSchema } from "@/components/SchemaForm";
import SecretPicker from "@/components/SecretPicker";
import StateView from "@/components/StateView";
import { type InstalledPlugin, type PluginSettings, getPluginSettings, savePluginSettings } from "@/lib/api/agents/plugins";
import { capabilityMeta } from "@/lib/capabilities";
import { pluginName } from "@/lib/pluginName";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    projectID: string;
    agentID: string;
    plugin: InstalledPlugin;
    /** Why the caller may not change settings, or choose a secret; "" if they may. */
    mayNotSave: string;
    mayNotChoose: string;
    onClose: () => void;
    onSaved: () => void;
}

// PluginSettingsDialog edits the settings of a plugin on one host. A setting that takes a
// secret gets one of the project, by name.
export default function PluginSettingsDialog({ open, ...of }: Props) {
    const t = useT();
    const { projectID, agentID, plugin, onClose } = of;
    const settings = useQuery({
        queryKey: ["plugin-settings", projectID, agentID, plugin.id],
        queryFn: () => getPluginSettings(projectID, agentID, plugin.id),
        // Read anew each time, and never exchanged while somebody edits.
        gcTime: 0,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        retry: false,
    });
    return (
        <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
            <DialogContent className="flex max-h-[90vh] flex-col sm:max-w-xl">
                <DialogHeader>
                    <DialogTitle>{t("plugins:settings.title", { plugin: pluginName(plugin) })}</DialogTitle>
                    <DialogDescription>{t("plugins:settings.description")}</DialogDescription>
                </DialogHeader>
                {!settings.data ? (
                    <StateView state="loading" what={t("plugins:settings.what")} error={settings.error} onRetry={settings.refetch} />
                ) : !settings.data.schema ? (
                    <StateView state="empty" title={t("plugins:settings.none")} description={t("plugins:settings.noneWhy")} />
                ) : (
                    <SettingsForm {...of} saved={settings.data} schema={settings.data.schema} />
                )}
            </DialogContent>
        </Dialog>
    );
}

function SettingsForm({ projectID, agentID, plugin, mayNotSave, mayNotChoose, saved, schema, onClose, onSaved }: Omit<Props, "open"> & { saved: PluginSettings; schema: JSONSchema }) {
    const t = useT();
    const [value, setValue] = useState(saved.settings);
    const takesSecrets = saved.secret_fields.length > 0;
    const save = useMutation({
        mutationFn: () => savePluginSettings(projectID, agentID, plugin.id, { version: saved.version, settings: filled(value) }),
        onSuccess: (now) => {
            if (now.not_sent) toast.warning(t("plugins:settings.notSent", { why: now.not_sent }));
            else toast.success(t("plugins:settings.saved", { plugin: pluginName(plugin) }));
            onSaved();
            onClose();
        },
    });
    const submit = (e: FormEvent) => {
        e.preventDefault();
        save.mutate();
    };
    return (
        <form onSubmit={submit} className="flex min-h-0 flex-col gap-4">
            <div className="-mx-1 grid min-h-0 gap-4 overflow-y-auto px-1">
                {saved.need && (
                    <Alert tone="warning" title={t("host:plugins.withoutSettings")}>
                        {t(`host:plugins.settingsNeed.${saved.need}`)}
                    </Alert>
                )}
                <SchemaForm
                    schema={schema}
                    value={value}
                    onChange={setValue}
                    secretFields={saved.secret_fields}
                    secretInput={(field) => <SecretPicker {...field} projectID={projectID} whyNot={mayNotChoose} />}
                />
                {takesSecrets && <WhoReads plugin={plugin} />}
                <InlineError error={save.error} />
            </div>
            <DialogFooter>
                <Button type="button" variant="outline" onClick={onClose}>
                    {t("common:actions.cancel")}
                </Button>
                <GatedButton type="submit" why={mayNotSave || (JSON.stringify(value).includes('"$secret"') ? mayNotChoose : "")} loading={save.isPending}>
                    {t("common:actions.save")}
                </GatedButton>
            </DialogFooter>
        </form>
    );
}

// filled is the settings without those that were left empty.
const filled = (value: Record<string, unknown>) => Object.fromEntries(Object.entries(value).filter(([, v]) => v !== undefined && v !== ""));

// WhoReads says what the plugin could do with a secret: all that it may reach.
function WhoReads({ plugin }: { plugin: InstalledPlugin }) {
    const t = useT();
    // These two reach nothing outside the agent.
    const reach = plugin.granted_capabilities
        .filter((family) => family !== "log" && family !== "sysinfo")
        .map((family) => plugin.declared_scopes?.find((s) => s.family === family) ?? { family });
    return (
        <Alert tone="info" title={t("plugins:settings.whoReads")}>
            <p>{t("plugins:settings.whoReadsWhy")}</p>
            <p className="mt-2">{t(reach.length > 0 ? "plugins:settings.reaches" : "plugins:settings.reachesNothing")}</p>
            <ul className="mt-1 grid gap-2">
                {reach.map((s) => (
                    <li key={s.family}>
                        {capabilityMeta(s.family).label}
                        <ScopeLines cap={s} />
                    </li>
                ))}
            </ul>
        </Alert>
    );
}
