import { useState } from "react";

import CapabilityConfirmDialog from "@/components/CapabilityConfirmDialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { type BulkInstallSource, startBulkInstall } from "@/lib/api/agents/plugins";
import type { MarketplacePlugin } from "@/lib/api/marketplace";
import { pluginName } from "@/lib/pluginName";
import ConfirmMarketplacePlugin from "@/pages/host/plugins/ConfirmMarketplacePlugin";
import { MarketplacePicker } from "@/pages/host/plugins/MarketplacePicker";
import {
    PluginFilesPicker,
    type PluginFilesState,
    readPluginBuild,
    usePluginFiles,
} from "@/pages/host/plugins/PluginFilesPicker";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { useT } from "@/i18n";

/** The build and grant approved in the first step. */
interface Approved {
    /** Name and version. */
    plugin: string;
    granted: string[];
    source: () => Promise<BulkInstallSource>;
}

// BulkInstallPluginDialog installs one plugin on many hosts (#508): pick a
// marketplace version or the files of a self-built plugin, grant its
// capabilities once for all hosts, then choose the hosts.
export default function BulkInstallPluginDialog(props: BulkDialogProps) {
    const t = useT();
    const files = usePluginFiles(props.open);
    const [approved, setApproved] = useState<Approved | null>(null);

    if (approved) {
        const { plugin, granted } = approved;
        return (
            <BulkStartDialog
                {...props}
                title={(count) => t("hosts:bulk.install.title", { plugin, count })}
                submit={(count) => t("hosts:bulk.install.submit", { count })}
                description={t("hosts:bulk.install.hint")}
                confirm={{
                    title: (count) => t("hosts:bulk.install.question", { plugin, count }),
                    label: t("common:actions.install"),
                    description: granted.length
                        ? t("hosts:bulk.install.grants", { capabilities: granted.join(", ") })
                        : t("hosts:bulk.install.grantsNone"),
                }}
                start={async (agentIDs) =>
                    startBulkInstall(props.projectID, agentIDs, props.selector, await approved.source())
                }
                extraActions={
                    <Button
                        type="button"
                        variant="outline"
                        onClick={() => setApproved(null)}
                    >
                        {t("common:actions.back")}
                    </Button>
                }
                data-testid="bulk-install-dialog"
            />
        );
    }
    return (
        <Dialog open={props.open} onOpenChange={props.onOpenChange}>
            <DialogContent className="sm:max-w-3xl" data-testid="bulk-install-dialog">
                <DialogHeader>
                    <DialogTitle>{t("hosts:bulk.install.pick")}</DialogTitle>
                    <DialogDescription>{t("hosts:bulk.install.pickHint")}</DialogDescription>
                </DialogHeader>
                <PickBuild files={files} onApprove={setApproved} />
            </DialogContent>
        </Dialog>
    );
}

// PickBuild chooses the build: a marketplace version (a click picks it) or
// the four files of a self-built plugin. Then its capabilities are granted.
function PickBuild({ files: state, onApprove }: { files: PluginFilesState; onApprove: (a: Approved) => void }) {
    const t = useT();
    const [market, setMarket] = useState<MarketplacePlugin | null>(null);
    const [reviewing, setReviewing] = useState(false);
    const { files, info } = state;
    return (
        <Tabs defaultValue="marketplace">
            <TabsList>
                <TabsTrigger value="marketplace">{t("layout:nav.marketplace")}</TabsTrigger>
                <TabsTrigger value="files">{t("hosts:bulk.install.files")}</TabsTrigger>
            </TabsList>
            <TabsContent value="marketplace">
                <MarketplacePicker open onPick={setMarket} />
                {market && (
                    <ConfirmMarketplacePlugin
                        picked={market}
                        onCancel={() => setMarket(null)}
                        onApprove={({ granted, buildSHA256 }) =>
                            onApprove({
                                plugin: `${pluginName({ ...market, id: market.plugin_id })} ${market.version}`,
                                granted,
                                source: () =>
                                    Promise.resolve({
                                        kind: "marketplace",
                                        pluginID: market.plugin_id,
                                        version: market.version,
                                        buildSHA256,
                                        grantedCapabilities: granted,
                                    }),
                            })
                        }
                    />
                )}
            </TabsContent>
            <TabsContent value="files" className="flex flex-col gap-3">
                <PluginFilesPicker state={state} />
                <div className="flex justify-end">
                    <Button disabled={!state.ready} onClick={() => setReviewing(true)}>
                        {t("hosts:bulk.install.review")}
                    </Button>
                </div>
                {info && (
                    <CapabilityConfirmDialog
                        open={reviewing}
                        onOpenChange={setReviewing}
                        pluginID={info.plugin_id}
                        pluginVersion={info.version}
                        pluginName={info.name}
                        description={info.description}
                        translations={info.translations}
                        declared={info.capabilities}
                        onApprove={(granted) =>
                            onApprove({
                                plugin: `${pluginName({ ...info, id: info.plugin_id })} ${info.version}`,
                                granted,
                                source: async () => ({ kind: "files", build: await readPluginBuild(files, info, granted) }),
                            })
                        }
                    />
                )}
            </TabsContent>
        </Tabs>
    );
}
