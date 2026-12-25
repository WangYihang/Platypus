import { CircleDot, CircleOff, ClipboardPaste, Maximize, Unplug } from "lucide-react";
import type { KeyboardEvent } from "react";

import OptionSelect from "@/components/OptionSelect";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";

import { QUALITIES, type Quality } from "./viewer";

interface Props {
    recorded: boolean;
    quality: Quality;
    // Left out if the protocol has one quality.
    onQuality?: (quality: Quality) => void;
    onType: (text: string) => void;
    /** The desktop may drop characters that its keyboard has not. */
    typesByLayout: boolean;
    onCtrlAltDel: () => void;
    // Left out if the project does not carry the clipboard.
    onPaste?: () => void;
    onFullScreen: () => void;
    onDisconnect: () => void;
}

// DesktopBar is what a browser cannot send to an open desktop by itself.
export default function DesktopBar({ recorded, quality, onQuality, onType, typesByLayout, onCtrlAltDel, onPaste, onFullScreen, onDisconnect }: Props) {
    const t = useT();
    function typed(e: KeyboardEvent<HTMLInputElement>) {
        // Enter that chooses a word of an input method does not send.
        if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
        onType(e.currentTarget.value || "\n");
        e.currentTarget.value = "";
    }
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
            <Button size="sm" variant="outline" onClick={onCtrlAltDel}>
                {t("desktop:bar.ctrlAltDel")}
            </Button>
            {onPaste && (
                <Button size="sm" variant="outline" onClick={onPaste}>
                    <ClipboardPaste /> {t("desktop:bar.paste")}
                </Button>
            )}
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
            <Input
                className="h-8 min-w-60 flex-1 text-xs"
                aria-label={t("desktop:bar.type")}
                placeholder={t("desktop:bar.typeHint")}
                autoComplete="off"
                spellCheck={false}
                onKeyDown={typed}
            />
            {typesByLayout && (
                <p className="w-full text-xs text-muted-foreground">
                    {t("desktop:bar.typeLayout")} {onPaste && t("desktop:bar.typePaste")}
                </p>
            )}
        </div>
    );
}
