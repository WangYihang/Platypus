import { CircleDot, CircleOff, Maximize, Unplug, Upload } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";

import OptionSelect from "@/components/OptionSelect";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

import DesktopKeys from "./DesktopKeys";
import { QUALITIES, type Quality } from "./viewer";

interface Props extends ComponentProps<typeof DesktopKeys> {
    recorded: boolean;
    quality: Quality;
    // Left out if the protocol has one quality.
    onQuality?: (quality: Quality) => void;
    /** The button to share it. */
    share?: ReactNode;
    onUpload: () => void;
    onFullScreen: () => void;
    onDisconnect: () => void;
}

// DesktopBar is above an open desktop.
export default function DesktopBar({ recorded, quality, onQuality, share, onUpload, onFullScreen, onDisconnect, ...keys }: Props) {
    const t = useT();
    return (
        <div className="flex flex-wrap items-center gap-2 bg-background">
            <Badge tone={recorded ? "danger" : "warning"}>
                {recorded ? <CircleDot /> : <CircleOff />} {t(recorded ? "desktop:bar.recorded" : "desktop:bar.notRecorded")}
            </Badge>
            <Button size="sm" variant="outline" onClick={onDisconnect}>
                <Unplug /> {t("desktop:bar.disconnect")}
            </Button>
            <Button size="sm" variant="outline" onClick={onFullScreen}>
                <Maximize /> {t("desktop:bar.fullScreen")}
            </Button>
            <Button size="sm" variant="outline" onClick={onUpload}>
                <Upload /> {t("drop:button")}
            </Button>
            {onQuality && (
                <OptionSelect
                    size="sm"
                    // Its list would be behind a full screen.
                    className="w-auto in-[:fullscreen]:hidden"
                    aria-label={t("desktop:bar.quality")}
                    value={quality}
                    onChange={(value) => onQuality(value as Quality)}
                    options={(Object.keys(QUALITIES) as Quality[]).map((value) => ({ value, label: t(`desktop:bar.${value}`) }))}
                />
            )}
            {share}
            <DesktopKeys {...keys} />
        </div>
    );
}
