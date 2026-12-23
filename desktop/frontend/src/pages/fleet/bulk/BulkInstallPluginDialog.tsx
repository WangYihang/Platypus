import { useState } from "react";

import CapabilityConfirmDialog, { type DeclaredCapability } from "@/components/CapabilityConfirmDialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { type BulkInstallSource, startBulkInstall } from "@/lib/api/agents/plugins";
import type { MarketplacePlugin } from "@/lib/api/marketplace";
import { MarketplacePicker, pickedDeclared } from "@/pages/host/plugins/MarketplacePicker";
import {
    PluginFilesPicker,
    type PluginFilesState,
    readPluginBuild,
    usePluginFiles,
} from "@/pages/host/plugins/PluginFilesPicker";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { useT } from "@/i18n";

/** The build chosen in the first step. */
interface Picked {
    id: string;
    name: string;
    version: string;
    declared: DeclaredCapability[];
    source: (granted: string[]) => Promise<BulkInstallSource>;
}

// BulkInstallPluginDialog installs one plugin on many hosts (#508): pick a
// marketplace version or the files of a self-built plugin, grant its
// capabilities once for all hosts, then choose the hosts.
export default function BulkInstallPluginDialog(props: BulkDialogProps) {
    const t = useT();
    const files = usePluginFiles(props.open);
    const [picked, setPicked] = useState<Picked | null>(null);
    const [granted, setGranted] = useState<string[] | null>(null);

    if (picked && granted) {
        const plugin = `${picked.name} ${picked.version}`;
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
                    startBulkInstall(props.projectID, agentIDs, props.selector, await picked.source(granted))
                }
                extraActions={
                    <Button
                        type="button"
                        variant="outline"
                        onClick={() => {
                            setGranted(null);
                            setPicked(null);
                        }}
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
                <PickBuild files={files} onPick={setPicked} />
                {picked && (
                    <CapabilityConfirmDialog
                        open
                        onOpenChange={(o) => !o && setPicked(null)}
                        pluginID={picked.id}
                        pluginVersion={picked.version}
                        pluginName={picked.name}
                        declared={picked.declared}
                        onApprove={setGranted}
                    />
                )}
            </DialogContent>
        </Dialog>
    );
}

function fromMarketplace(p: MarketplacePlugin): Picked {
    return {
        id: p.plugin_id,
        name: p.name,
        version: p.version,
        declared: pickedDeclared(p),
        source: (grantedCapabilities) =>
            Promise.resolve({ kind: "marketplace", pluginID: p.plugin_id, version: p.version, grantedCapabilities }),
    };
}

function fromFiles({ files, info }: PluginFilesState): Picked | null {
    if (!info) return null;
    return {
        id: info.plugin_id,
        name: info.name,
        version: info.version,
        declared: info.capabilities,
        source: async (granted) => ({ kind: "files", build: await readPluginBuild(files, info, granted) }),
    };
}

// PickBuild chooses the build: a marketplace version (a click picks it) or
// the four files of a self-built plugin.
function PickBuild({ files, onPick }: { files: PluginFilesState; onPick: (p: Picked | null) => void }) {
    const t = useT();
    return (
        <Tabs defaultValue="marketplace">
            <TabsList>
                <TabsTrigger value="marketplace">{t("layout:nav.marketplace")}</TabsTrigger>
                <TabsTrigger value="files">{t("hosts:bulk.install.files")}</TabsTrigger>
            </TabsList>
            <TabsContent value="marketplace">
                <MarketplacePicker open onPick={(p) => onPick(fromMarketplace(p))} />
            </TabsContent>
            <TabsContent value="files" className="flex flex-col gap-3">
                <PluginFilesPicker state={files} />
                <div className="flex justify-end">
                    <Button disabled={!files.ready} onClick={() => onPick(fromFiles(files))}>
                        {t("hosts:bulk.install.review")}
                    </Button>
                </div>
            </TabsContent>
        </Tabs>
    );
}
