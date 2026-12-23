import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { type Host, listHosts } from "@/lib/api";
import type { PluginUpdate } from "@/lib/api/agents/plugins";
import { qk } from "@/lib/queryKeys";
import BulkPluginUpgradeDialog from "@/pages/fleet/bulk/BulkPluginUpgradeDialog";
import { useT } from "@/i18n";

// PluginUpgradeButton opens the bulk upgrade of a plugin on the hosts that
// are behind; with several plugins a menu asks which. The host list is
// only loaded then.
export default function PluginUpgradeButton({
    projectID,
    label,
    updates,
}: {
    projectID: string;
    label: string;
    updates: PluginUpdate[];
}) {
    const t = useT();
    const qc = useQueryClient();
    const [open, setOpen] = useState<{ update: PluginUpdate; hosts: Host[] } | null>(null);
    const start = useMutation({
        mutationFn: async (update: PluginUpdate) => {
            const hosts = await qc.fetchQuery({ queryKey: qk.hosts(projectID), queryFn: () => listHosts(projectID) });
            const behind = new Set(update.behind_agent_ids);
            return { update, hosts: hosts.filter((h) => h.agent_id && behind.has(h.agent_id)) };
        },
        onSuccess: setOpen,
    });
    const [only] = updates;

    return (
        <div className="flex flex-col items-start gap-2">
            {updates.length === 1 && only ? (
                <Button size="sm" variant="outline" loading={start.isPending} onClick={() => start.mutate(only)}>
                    {label}
                </Button>
            ) : (
                <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                        <Button size="sm" variant="outline" loading={start.isPending}>
                            {label}
                        </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                        {updates.map((u) => (
                            <DropdownMenuItem
                                key={`${u.plugin_id}|${u.publisher_key_id}`}
                                onSelect={() => start.mutate(u)}
                            >
                                <Mono>
                                    {u.plugin_id} {u.latest_version}
                                </Mono>
                            </DropdownMenuItem>
                        ))}
                    </DropdownMenuContent>
                </DropdownMenu>
            )}
            <InlineError error={start.error} what={t("overview:hostsFailed")} />
            {open && (
                <BulkPluginUpgradeDialog
                    projectID={projectID}
                    update={open.update}
                    hosts={open.hosts}
                    open
                    onOpenChange={(o) => !o && setOpen(null)}
                />
            )}
        </div>
    );
}
