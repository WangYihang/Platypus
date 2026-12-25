import { CircleDot, CircleOff, ClipboardPaste, Maximize, Unplug } from "lucide-react";
import type { KeyboardEvent } from "react";

import OptionSelect from "@/components/OptionSelect";
import UsageBar from "@/components/UsageBar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { palette } from "@/layout/theme";

import { QUALITIES, type Quality } from "./viewer";

interface Props {
    recorded: boolean;
    quality: Quality;
    // Left out if the protocol has one quality.
    onQuality?: (quality: Quality) => void;
    onType: (text: string) => void;
    /** How much of a long text is typed, from 0 to 1. */
    typing?: number;
    onCancelTyping: () => void;
    /** The desktop may drop characters that its keyboard has not. */
    typesByLayout: boolean;
    onCtrlAltDel: () => void;
    // Left out if the project does not carry the clipboard.
    onPaste?: () => void;
    onFullScreen: () => void;
    onDisconnect: () => void;
}

// DesktopBar is what a browser cannot send to an open desktop by itself.
export default function DesktopBar({ recorded, quality, onQuality, onType, typing, onCancelTyping, typesByLayout, onCtrlAltDel, onPaste, onFullScreen, onDisconnect }: Props) {
    const t = useT();
    function typed(e: KeyboardEvent<HTMLInputElement>) {
        // Enter that chooses a word of an input method does not send.
        if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
        e.preventDefault(); // or Cancel, which gets the focus, would be pressed with it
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
            <Button size="sm" variant="outline" disabled={typing !== undefined} onClick={onCtrlAltDel}>
                {t("desktop:bar.ctrlAltDel")}
            </Button>
            {onPaste && (
                <Button size="sm" variant="outline" disabled={typing !== undefined} onClick={onPaste}>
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
            {typing === undefined ? (
                <Input
                    className="h-8 min-w-60 flex-1 text-xs"
                    aria-label={t("desktop:bar.type")}
                    placeholder={t("desktop:bar.typeHint")}
                    autoComplete="off"
                    spellCheck={false}
                    onKeyDown={typed}
                />
            ) : (
                <div className="flex min-w-60 flex-1 items-center gap-2 text-xs">
                    <span>{t("desktop:bar.typing")}</span>
                    <UsageBar value={typing * 100} label={t("desktop:bar.typing")} color={palette.textSecondary} />
                    {/* It has the focus: the desktop takes no keys until the text is through. */}
                    <Button autoFocus size="sm" variant="outline" onClick={onCancelTyping}>
                        {t("common:actions.cancel")}
                    </Button>
                </div>
            )}
            {typesByLayout && (
                <p className="w-full text-xs text-muted-foreground">
                    {t("desktop:bar.typeLayout")} {onPaste && t("desktop:bar.typePaste")}
                </p>
            )}
        </div>
    );
}
