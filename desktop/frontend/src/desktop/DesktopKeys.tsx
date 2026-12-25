import { ClipboardPaste } from "lucide-react";
import type { KeyboardEvent } from "react";

import UsageBar from "@/components/UsageBar";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { palette } from "@/layout/theme";

interface Props {
    onType: (text: string) => void;
    /** How much of a long text is typed, from 0 to 1. */
    typing?: number;
    onCancelTyping: () => void;
    /** The desktop may drop characters that its keyboard has not. */
    typesByLayout: boolean;
    onCtrlAltDel: () => void;
    // Left out if the project does not carry the clipboard.
    onPaste?: () => void;
}

/** DesktopKeys is what a browser cannot type into a desktop by itself. */
export default function DesktopKeys({ onType, typing, onCancelTyping, typesByLayout, onCtrlAltDel, onPaste }: Props) {
    const t = useT();
    function typed(e: KeyboardEvent<HTMLInputElement>) {
        // Enter that chooses a word of an input method does not send.
        if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
        e.preventDefault(); // or Cancel, which gets the focus, would be pressed with it
        onType(e.currentTarget.value || "\n");
        e.currentTarget.value = "";
    }
    return (
        <>
            <Button size="sm" variant="outline" disabled={typing !== undefined} onClick={onCtrlAltDel}>
                {t("desktop:bar.ctrlAltDel")}
            </Button>
            {onPaste && (
                <Button size="sm" variant="outline" disabled={typing !== undefined} onClick={onPaste}>
                    <ClipboardPaste /> {t("desktop:bar.paste")}
                </Button>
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
        </>
    );
}

/** For onKeyDownCapture: the clipboard is read when somebody pastes, and at no other time. */
export const pasteKey = (paste: () => void) => (e: KeyboardEvent) => {
    if (e.code !== "KeyV" || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
    e.preventDefault();
    e.stopPropagation();
    paste();
};
