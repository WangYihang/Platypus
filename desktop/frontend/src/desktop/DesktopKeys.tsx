import { ClipboardPaste } from "lucide-react";
import type { KeyboardEvent } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { t, useT } from "@/i18n";
import { readText } from "@/lib/clipboard";

import type { Viewer } from "./viewer";

interface Props {
    onType: (text: string) => void;
    /** The desktop may drop characters that its keyboard has not. */
    typesByLayout: boolean;
    onCtrlAltDel: () => void;
    // Left out if the project does not carry the clipboard.
    onPaste?: () => void;
}

/** DesktopKeys is what a browser cannot type into a desktop by itself. */
export default function DesktopKeys({ onType, typesByLayout, onCtrlAltDel, onPaste }: Props) {
    const t = useT();
    function typed(e: KeyboardEvent<HTMLInputElement>) {
        // Enter that chooses a word of an input method does not send.
        if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
        onType(e.currentTarget.value || "\n");
        e.currentTarget.value = "";
    }
    return (
        <>
            <Button size="sm" variant="outline" onClick={onCtrlAltDel}>
                {t("desktop:bar.ctrlAltDel")}
            </Button>
            {onPaste && (
                <Button size="sm" variant="outline" onClick={onPaste}>
                    <ClipboardPaste /> {t("desktop:bar.paste")}
                </Button>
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
        </>
    );
}

type Pastes = Pick<Viewer, "paste" | "focus">;

/** Puts what is in the clipboard of the user into a desktop. */
export async function pasteInto(viewer: Pastes | null | undefined) {
    try {
        viewer?.paste?.(await readText());
        viewer?.focus();
    } catch {
        toast.error(t("desktop:bar.pasteFailed"));
    }
}

/** For onKeyDownCapture: the clipboard is read when somebody pastes, and at no other time. */
export const pasteKey = (paste: () => void) => (e: KeyboardEvent) => {
    if (e.code !== "KeyV" || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
    e.preventDefault();
    e.stopPropagation();
    paste();
};
