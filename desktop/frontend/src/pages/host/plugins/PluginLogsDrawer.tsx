import { useT } from "@/i18n";

import {
    Sheet,
    SheetContent,
    SheetDescription,
    SheetHeader,
    SheetTitle,
} from "@/components/ui/sheet";
import { ScrollArea } from "@/components/ui/scroll-area";

import { InstalledPlugin } from "../../../lib/api/agents/plugins";
import HostLogsView, { HOST_LOGS_REFRESH_MS } from "../logs/HostLogsView";
import { pluginName } from "@/lib/pluginName";

interface Props {
    projectID: string;
    /** The host's id; forwarded logs are kept per host on the server. */
    hostID: string;
    /** Open when non-null. Closing fires onClose; the parent unsets
     *  this back to null. */
    plugin: InstalledPlugin | null;
    onClose: () => void;
}

// PluginLogsDrawer shows one plugin's recent log lines. Since #418 it
// reads the server's forwarded-log window for the host (filtered to
// this plugin) instead of asking the agent for its in-memory ring, so
// what it shows follows the project's log forwarding level.
export default function PluginLogsDrawer({ projectID, hostID, plugin, onClose }: Props) {
    const t = useT();
    const open = plugin !== null;
    return (
        <Sheet
            open={open}
            onOpenChange={(next) => {
                if (!next) onClose();
            }}
        >
            <SheetContent side="right" className="w-[640px] sm:max-w-none">
                <SheetHeader>
                    <SheetTitle>{plugin ? pluginName(plugin) : t("logs:view.title")}</SheetTitle>
                    <SheetDescription>
                        {t("logs:view.pluginDescription", {
                            seconds: HOST_LOGS_REFRESH_MS / 1000,
                        })}
                    </SheetDescription>
                </SheetHeader>
                <ScrollArea className="h-[calc(100vh-180px)] px-4">
                    {plugin && (
                        <HostLogsView
                            projectID={projectID}
                            hostID={hostID}
                            plugin={plugin.id}
                            active={open}
                        />
                    )}
                </ScrollArea>
            </SheetContent>
        </Sheet>
    );
}
