import { HardDrive } from "lucide-react";

import StateView from "@/components/StateView";
import UsageBar from "@/components/UsageBar";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import type { HostSysInfoDisk } from "@/lib/api";
import { useHostContext } from "../HostContext";
import { formatBytes } from "../format";
import { isDrive } from "./paths";

// DriveList is what is above the directories of a Windows host: its drives.
// They come with the facts of the host, which the page has already.
export default function DriveList({ onOpen }: { onOpen: (path: string) => void }) {
    const t = useT();
    const { sysInfo, sysInfoError, refreshSysInfo } = useHostContext();
    if (!sysInfo) {
        return <StateView state="loading" what={t("files:drives.these")} error={sysInfoError} onRetry={refreshSysInfo} />;
    }
    // A volume can also be in a folder of another drive.
    const drives = (sysInfo.disks ?? [])
        .filter((d): d is HostSysInfoDisk & { mountpoint: string } => isDrive(d.mountpoint ?? ""))
        .sort((a, b) => a.mountpoint.localeCompare(b.mountpoint));
    if (drives.length === 0) {
        return <StateView state="empty" title={t("files:drives.none")} description={t("files:drives.noneHint")} />;
    }
    return (
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(17rem,100%),1fr))] content-start gap-3">
            {drives.map((d) => (
                <li key={d.mountpoint}>
                    <Drive drive={d} onOpen={() => onOpen(`${d.mountpoint.slice(0, 2)}\\`)} />
                </li>
            ))}
        </ul>
    );
}

function Drive({ drive, onOpen }: { drive: HostSysInfoDisk; onOpen: () => void }) {
    const t = useT();
    const { mountpoint = "", label, fstype, total_bytes: total = 0, used_bytes: used = 0 } = drive;
    const letter = mountpoint.slice(0, 2);
    return (
        <Button variant="outline" onClick={onOpen} className="h-auto w-full items-start justify-start gap-3 p-4 font-normal">
            <HardDrive aria-hidden className="mt-0.5 size-5 shrink-0 text-text-secondary" />
            <span className="grid min-w-0 flex-1 gap-1.5 text-left">
                <span className="flex items-baseline gap-2">
                    <span className="font-mono font-medium">{letter}</span>
                    <span className="truncate">{label}</span>
                    <span className="ml-auto text-xs text-text-secondary">{fstype}</span>
                </span>
                {total > 0 && (
                    <>
                        <UsageBar value={(used / total) * 100} width="100%" label={t("host:info.usageOf", { mount: letter })} style={{ width: "100%" }} />
                        <span className="text-xs text-text-secondary">
                            {t("files:drives.used", { used: formatBytes(used), total: formatBytes(total) })}
                        </span>
                    </>
                )}
            </span>
        </Button>
    );
}
