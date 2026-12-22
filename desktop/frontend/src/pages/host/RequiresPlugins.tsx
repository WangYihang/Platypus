import { ReactNode, useState } from "react";
import { CheckCircle2, Plus, ShieldAlert } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";

import { font, palette, space } from "../../layout/theme";
import { humanizeError } from "../../lib/humanizeError";
import {
    installFromSystem,
} from "../../lib/api/agents/plugins";
import { listSystemPlugins, SystemPlugin } from "../../lib/api/system_plugins";
import { useQuery } from "@tanstack/react-query";

import { Activity } from "./ActivityBar";
import { missingFor, useInstalledPluginIDs } from "../../lib/activityPlugins";
import { useHostContext } from "./HostContext";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import PluginItem from "./PluginItem";

interface Props {
    projectID: string;
    agentID: string;
    activity: Activity;
    children: ReactNode;
}

// RequiresPlugins is the activity-tab guard that swaps the body
// for an install guide when the operator's allowlist didn't
// include all plugins the tab needs.
//
// Lifecycle:
//   1. Pulls installed plugins via useInstalledPluginIDs (shared
//      query-key with PluginsTab so a successful install there
//      reactively re-renders this tab).
//   2. Computes missing = required − installed.
//   3. While the query is loading or all plugins are present,
//      passes children through unchanged — the tab's own loader
//      paints during that brief window.
//   4. Otherwise renders InstallGuide which lists the missing
//      plugins, surfaces their declared capabilities (so the
//      operator sees what they're authorising), and provides a
//      one-click "Install all" button that installs each missing
//      plugin from the system catalog with the same capabilities
//      it already declares (system plugins are pre-vetted by the
//      publisher key, so we don't re-prompt for per-cap approval
//      — that gate already happened at enroll time when the
//      operator picked the baseline allowlist).
export default function RequiresPlugins({
    projectID,
    agentID,
    activity,
    children,
}: Props) {
    const installed = useInstalledPluginIDs(projectID, agentID);
    const { host } = useHostContext();
    const missing = missingFor(activity, installed.ids, host.os ?? "");

    if (installed.error) {
        return (
            <StateView
                state="error"
                what="this host's plugins"
                error={installed.error}
                onRetry={installed.refetch}
            />
        );
    }
    if (missing.length === 0) {
        return <>{children}</>;
    }
    return (
        <InstallGuide
            projectID={projectID}
            agentID={agentID}
            activity={activity}
            missingIDs={missing}
        />
    );
}

// InstallGuide is the panel rendered in place of the tab body when
// one or more required plugins are missing. It mirrors the system
// catalog (so the operator sees the plugin name + capabilities it
// would grant, not just an opaque id) and lets them install each
// missing plugin individually OR all at once.
function InstallGuide({
    projectID,
    agentID,
    activity,
    missingIDs,
}: {
    projectID: string;
    agentID: string;
    activity: Activity;
    missingIDs: string[];
}) {
    const queryClient = useQueryClient();
    const catalog = useQuery({
        queryKey: ["system-plugins-catalog"],
        queryFn: () => listSystemPlugins(),
        staleTime: 5 * 60 * 1000, // 5min — catalog doesn't churn
    });
    const [installing, setInstalling] = useState<Set<string>>(new Set());

    const installOne = useMutation({
        mutationFn: async (entry: SystemPlugin) => {
            // System plugins live on the server's local disk under
            // <data-dir>/system-plugins/. The dedicated install_system
            // endpoint reads them from there + streams to the agent
            // via the same install pipeline the marketplace path uses.
            // The capability set we pass in is what the manifest
            // declares — system plugins are signed by the trusted
            // publisher key, so granting their declared caps wholesale
            // matches the trust the operator already gave at enroll
            // time when they accepted the system bundle.
            return installFromSystem(projectID, agentID, {
                pluginID: entry.id,
                version: entry.version,
                grantedCapabilities: entry.capabilities,
            });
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
            toast.success(`Installed ${entry.name}`);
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
                what="the plugin catalog"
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
            data-testid={`requires-plugins-${activity}`}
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
                        This view needs {missingIDs.length === 1 ? "1 plugin" : `${missingIDs.length} plugins`}
                    </h2>
                    <p
                        style={{
                            margin: 0,
                            fontSize: font.size.sm,
                            color: palette.textSecondary,
                        }}
                    >
                        Capabilities here run inside signed wasm plugins. The
                        agent's baseline didn't include the plugins this tab
                        depends on — install them below to enable it. You can
                        also install via the Plugins tab on the left.
                    </p>
                </div>
            </div>

            <ul className="grid gap-2">
                {entries.map(({ id, entry }) => (
                    <PluginItem
                        key={id}
                        id={id}
                        name={entry?.name ?? id}
                        version={entry?.version}
                        description={entry?.description}
                        capabilities={entry?.capabilities}
                        actions={
                            <Button
                                size="sm"
                                disabled={!entry}
                                loading={installing.has(id)}
                                onClick={() => entry && installOne.mutate(entry)}
                            >
                                <Plus />
                                {entry ? "Install" : "Unavailable"}
                            </Button>
                        }
                    >
                        {!entry && (
                            <p className="text-xs text-warning">
                                Not in the server's system-plugin catalog. Ask your operator to seed{" "}
                                <Mono>{"<data-dir>/system-plugins/"}</Mono> or pick a different baseline at
                                enroll time.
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
                        Install all {installable.length}
                    </Button>
                </div>
            )}
        </div>
    );
}
