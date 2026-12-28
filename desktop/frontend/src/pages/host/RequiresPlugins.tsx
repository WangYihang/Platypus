import { ReactNode, useState } from "react";
import { CheckCircle2, Plus, ShieldAlert } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";

import { font, palette, space } from "../../layout/theme";
import {
    installFromSystem,
} from "../../lib/api/agents/plugins";
import { listSystemPlugins, SystemPlugin } from "../../lib/api/system_plugins";
import { useQuery } from "@tanstack/react-query";

import { useHostContext } from "./HostContext";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import PluginItem from "./PluginItem";
import { type HostView, guidesInstall, missingPlugins, readLive, viewLimits } from "./views";
import Trans from "@/i18n/Trans";
import { humanizeError } from "@/lib/humanizeError";
import { useT, withTexts } from "@/i18n";
import { pluginAbout, pluginName } from "@/lib/pluginName";

// Not with every page of a host.
const loadInstallErrors = withTexts(() => import("./plugins/installErrors"), "plugins");

interface Props {
    projectID: string;
    agentID: string;
    view: HostView;
    children: ReactNode;
}

// RequiresPlugins stands in front of a view: it shows the view when the host
// can serve it and the caller may open it, else why not. A view of stored data stays when the
// host is offline; one that needs a plugin the host lacks makes way for the
// guide that installs it.
export default function RequiresPlugins({ projectID, agentID, view, children }: Props) {
    const t = useT();
    const { host, live, installed, preparing, access } = useHostContext();
    const missing = missingPlugins(view, host.os ?? "", installed);

    if (view.needs && !access.can(view.needs)) {
        return access.known ? (
            <StateView state="denied" what={view.title} need={access.need(view.needs)} />
        ) : (
            <StateView state="loading" error={access.error} onRetry={access.refetch} />
        );
    }
    if (readLive(view, host.os ?? "") && !live) {
        return (
            <StateView
                state="empty"
                title={t("host:requires.online", { view: view.title })}
                description={t("host:requires.onlineWhy")}
            />
        );
    }
    if (live && missing.length > 0) {
        if (preparing) return <StateView state="empty" title={t("prepare:waiting.view", { view: view.title })} description={t("prepare:waiting.viewWhy")} />;
        if (guidesInstall(view, host.os ?? "")) return <InstallGuide projectID={projectID} agentID={agentID} missingIDs={missing} />;
    }
    const limits = viewLimits(view, host.os ?? "");
    return (
        <>
            {limits && <p className="mb-3 text-xs text-muted-foreground">{limits}</p>}
            {children}
        </>
    );
}

// InstallGuide is the panel rendered in place of the tab body when
// one or more required plugins are missing. It mirrors the system
// catalog (so the operator sees the plugin name + capabilities it
// would grant, not just an opaque id) and lets them install each
// missing plugin individually OR all at once.
export function InstallGuide({
    projectID,
    agentID,
    missingIDs,
}: {
    projectID: string;
    agentID: string;
    missingIDs: string[];
}) {
    const t = useT();
    const queryClient = useQueryClient();
    const catalog = useQuery({
        queryKey: ["system-plugins-catalog"],
        queryFn: () => listSystemPlugins(),
        staleTime: 5 * 60 * 1000, // 5min — catalog doesn't churn
    });
    const [installing, setInstalling] = useState<Set<string>>(new Set());

    const installOne = useMutation({
        mutationFn: async (entry: SystemPlugin) => {
            const { explainInstallError, pluginInstalled } = await loadInstallErrors();
            try {
                // A system plugin gets all that its manifest declares: it is signed by the
                // system publisher, whom the operator trusts already.
                const task = await installFromSystem(projectID, agentID, {
                    pluginID: entry.id,
                    version: entry.version,
                    grantedCapabilities: entry.capabilities,
                });
                await pluginInstalled(projectID, task);
            } catch (err) {
                throw new Error(explainInstallError(err), { cause: err });
            }
        },
        onMutate: (entry) => {
            setInstalling((s) => new Set(s).add(entry.id));
        },
        onSettled: (_data, _err, entry) => {
            setInstalling((s) => {
                const next = new Set(s);
                next.delete(entry.id);
                return next;
            });
        },
        onSuccess: (_res, entry) => {
            toast.success(t("host:plugins.installed", { plugin: pluginName(entry) }));
            void queryClient.invalidateQueries({
                queryKey: ["agent-plugins", projectID, agentID],
            });
        },
        onError: (err) => {
            toast.error(humanizeError(err));
        },
    });

    if (!catalog.data) {
        return (
            <StateView
                state="loading"
                what={t("host:requires.catalog")}
                error={catalog.error}
                onRetry={catalog.refetch}
            />
        );
    }

    const catalogByID = new Map(
        (catalog.data ?? []).map((p) => [p.id, p] as const),
    );
    const entries: { id: string; entry: SystemPlugin | null }[] = missingIDs.map(
        (id) => ({ id, entry: catalogByID.get(id) ?? null }),
    );
    const installable = entries
        .map((e) => e.entry)
        .filter((e): e is SystemPlugin => e !== null);
    const allInstalling = installable.length > 0 && installable.every((e) => installing.has(e.id));

    return (
        <div
            data-testid="requires-plugins"
            style={{
                display: "flex",
                flexDirection: "column",
                gap: space[4],
                padding: space[5],
                maxWidth: 720,
                margin: "0 auto",
            }}
        >
            <div style={{ display: "flex", gap: space[3], alignItems: "flex-start" }}>
                <ShieldAlert className="size-6 shrink-0" style={{ color: palette.warning }} />
                <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                    <h2 style={{ margin: 0, fontSize: font.size.base, fontWeight: 600 }}>
                        {t("host:requires.plugins", { count: missingIDs.length })}
                    </h2>
                    <p
                        style={{
                            margin: 0,
                            fontSize: font.size.sm,
                            color: palette.textSecondary,
                        }}
                    >
                        {t("host:requires.why")}
                    </p>
                </div>
            </div>

            <ul className="grid gap-2">
                {entries.map(({ id, entry }) => (
                    <PluginItem
                        key={id}
                        id={id}
                        name={entry ? pluginName(entry) : id}
                        version={entry?.version}
                        description={entry ? pluginAbout(entry) : undefined}
                        capabilities={entry?.capabilities}
                        actions={
                            <Button
                                size="sm"
                                disabled={!entry}
                                loading={installing.has(id)}
                                onClick={() => entry && installOne.mutate(entry)}
                            >
                                <Plus />
                                {entry ? t("common:actions.install") : t("host:requires.unavailable")}
                            </Button>
                        }
                    >
                        {!entry && (
                            <p className="text-xs text-warning">
                                <Trans k="host:requires.notInCatalog" parts={{ dir: <Mono>{"<data-dir>/system-plugins/"}</Mono> }} />
                            </p>
                        )}
                    </PluginItem>
                ))}
            </ul>

            {installable.length > 1 && (
                <div style={{ display: "flex", justifyContent: "flex-end" }}>
                    <Button
                        onClick={() => {
                            for (const entry of installable) {
                                if (!installing.has(entry.id)) {
                                    installOne.mutate(entry);
                                }
                            }
                        }}
                        loading={allInstalling}
                    >
                        <CheckCircle2 />
                        {t("host:requires.installAll", { n: installable.length })}
                    </Button>
                </div>
            )}
        </div>
    );
}
