import { type PluginUpdate, startBulkPluginUpgrade } from "@/lib/api/agents/plugins";
import PublisherBadge from "@/pages/host/plugins/PublisherBadge";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// BulkPluginUpgradeDialog upgrades one plugin on the hosts that run an
// older version of it (#475).
export default function BulkPluginUpgradeDialog({
    update,
    ...props
}: Omit<BulkDialogProps, "selector"> & { update: PluginUpdate }) {
    const t = useT();
    const version = update.latest_version ?? "";
    const more = update.hosts_behind - props.hosts.length;
    return (
        <BulkStartDialog
            {...props}
            selector=""
            title={(count) => t("hosts:bulk.plugin.title", { plugin: update.plugin_id, version, count })}
            submit={(count) => t("hosts:bulk.upgrade.submit", { count })}
            description={
                <>
                    <Trans
                        k="hosts:bulk.plugin.signedBy"
                        values={{ key: update.publisher_key_id }}
                        parts={{ code: <span className="font-mono text-xs" /> }}
                    />{" "}
                    <PublisherBadge status={update.publisher_status} keyID={update.publisher_key_id} />
                </>
            }
            confirm={{
                title: (count) => t("hosts:bulk.plugin.question", { plugin: update.plugin_id, version, count }),
                label: t("hosts:upgrades.do"),
                description: t("hosts:bulk.plugin.why"),
            }}
            lookOnly={false}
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
                    {t("hosts:bulk.plugin.more", { count: more })}
                </p>
            )}
        </BulkStartDialog>
    );
}
