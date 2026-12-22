import { type PluginUpdate, startBulkPluginUpgrade } from "@/lib/api/agents/plugins";
import PublisherBadge from "@/pages/host/plugins/PublisherBadge";

import { plural } from "../agentUpgrades";
import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";

// BulkPluginUpgradeDialog upgrades one plugin on the hosts that run an
// older version of it (#475).
export default function BulkPluginUpgradeDialog({
    update,
    ...props
}: Omit<BulkDialogProps, "selector"> & { update: PluginUpdate }) {
    const version = update.latest_version ?? "";
    const more = update.hosts_behind - props.hosts.length;
    return (
        <BulkStartDialog
            {...props}
            selector=""
            verb={`Upgrade ${update.plugin_id} to ${version}`}
            description={
                <>
                    Signed by <span className="font-mono text-xs">{update.publisher_key_id}</span>{" "}
                    <PublisherBadge status={update.publisher_status} keyID={update.publisher_key_id} />
                </>
            }
            confirm={{
                label: "Upgrade",
                description:
                    "Each host keeps the capabilities it granted. A host whose change widens what the plugin may do is not touched and waits for your approval.",
            }}
            start={(agentIDs) =>
                startBulkPluginUpgrade(
                    props.projectID,
                    agentIDs,
                    `plugin_updates:${update.plugin_id}`,
                    update.plugin_id,
                    version,
                )
            }
            data-testid="bulk-plugin-upgrade-dialog"
        >
            {more > 0 && (
                <p className="text-sm text-text-secondary">
                    {plural(more, "more host runs", "more hosts run")} an older version; upgrade them in a second task.
                </p>
            )}
        </BulkStartDialog>
    );
}
