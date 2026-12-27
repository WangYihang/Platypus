import { type ComponentProps, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import { Alert } from "@/components/ui/alert";
import FormDialog from "@/components/FormDialog";
import { ScopeLines } from "@/components/CapabilityConfirmDialog";
import SchemaForm from "@/components/SchemaForm";
import SecretPicker from "@/components/SecretPicker";
import StateView from "@/components/StateView";
import { type InstalledPlugin, type PluginSettings, getPluginSettings, savePluginSettings } from "@/lib/api/agents/plugins";
import { ApiError } from "@/lib/apiError";
import { capabilityMeta } from "@/lib/capabilities";
import { pluginName } from "@/lib/pluginName";
import { useT } from "@/i18n";
import type { StillHere } from "@/components/useAction";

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
export default function PluginSettingsDialog({ open, projectID, agentID, plugin, mayNotSave, mayNotChoose, onClose, onSaved }: Props) {
    const t = useT();
    const settings = useQuery({
        queryKey: ["plugin-settings", projectID, agentID, plugin.id],
        queryFn: () => getPluginSettings(projectID, agentID, plugin.id),
        // Read anew each time, and never exchanged while somebody edits.
        gcTime: 0,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        retry: false,
    });
    const [edited, setEdited] = useState<Record<string, unknown>>();
    const saved = settings.data;
    const value = edited ?? saved?.settings ?? {};
    const why = mayNotSave || (JSON.stringify(value).includes('"$secret"') ? mayNotChoose : "");

    async function save({ digest }: PluginSettings, here: StillHere) {
        let now: PluginSettings;
        try {
            now = await savePluginSettings(projectID, agentID, plugin.id, { digest, settings: filled(value) });
        } catch (e) {
            if (!(e instanceof ApiError && e.code === "changed_meanwhile")) throw e;
            // What was entered stays; below it is what the plugin may do now.
            await settings.refetch();
            throw new Error(t("plugins:settings.changed"));
        }
        if (now.not_sent) toast.warning(t("plugins:settings.notSent", { why: now.not_sent }));
        else toast.success(t("plugins:settings.saved", { plugin: pluginName(plugin) }));
        onSaved();
        if (here()) onClose();
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={(o) => !o && onClose()}
            title={t("plugins:settings.title", { plugin: pluginName(plugin) })}
            description={t("plugins:settings.description")}
            submitDisabled={why !== ""}
            onSubmit={saved?.schema && ((here) => save(saved, here))}
        >
            {!saved ? (
                <StateView state="loading" what={t("plugins:settings.what")} error={settings.error} onRetry={settings.refetch} />
            ) : (
                <SettingsFields saved={saved} value={value} onChange={setEdited}
                    secretInput={(field) => <SecretPicker {...field} projectID={projectID} whyNot={mayNotChoose} />} />
            )}
            {mayNotSave && <p className="text-xs text-text-muted">{mayNotSave}</p>}
        </FormDialog>
    );
}

function SettingsFields({ saved, ...form }: { saved: PluginSettings } & Pick<ComponentProps<typeof SchemaForm>, "value" | "onChange" | "secretInput">) {
    const t = useT();
    if (!saved.schema) return <StateView state="empty" title={t("plugins:settings.none")} description={t("plugins:settings.noneWhy")} />;
    return (
        <>
            {saved.need && (
                <Alert tone="warning" title={t("host:plugins.withoutSettings")}>
                    {t(`host:plugins.settingsNeed.${saved.need}`)}
                </Alert>
            )}
            <SchemaForm schema={saved.schema} secretFields={saved.secret_fields} {...form} />
            {saved.secret_fields.length > 0 && <WhoReads plugin={saved} />}
        </>
    );
}

// filled is the settings without those that were left empty.
const filled = (value: Record<string, unknown>) => Object.fromEntries(Object.entries(value).filter(([, v]) => v !== undefined && v !== ""));

// WhoReads says what the plugin could do with a secret: all that it may reach.
// It shows what the digest is of, not what the page knew of the plugin before.
function WhoReads({ plugin }: { plugin: PluginSettings }) {
    const t = useT();
    // These two reach nothing outside the agent.
    const reach = plugin.granted_capabilities
        .filter((family) => family !== "log" && family !== "sysinfo")
        .map((family) => plugin.declared_scopes.find((s) => s.family === family) ?? { family });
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
            <p className="mt-2">{t("plugins:settings.madeBy", { version: plugin.version, key: plugin.publisher_key_id })}</p>
        </Alert>
    );
}
