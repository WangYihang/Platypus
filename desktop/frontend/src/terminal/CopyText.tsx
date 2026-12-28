import type { Terminal } from "@xterm/xterm";
import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { canCopy, copyText } from "@/lib/clipboard";

import { terminals } from "./touchKeys";

type OfHistory = { terminalText?: string } | null;

/** The text of a terminal for the fingers of a phone, which can select nothing in xterm. It
 *  lies over the terminal and stays as it was. The Back of the browser closes it. */
export function useCopyText(shellId: string) {
    const [text, setText] = useState("");
    const navigate = useNavigate();
    const location = useLocation();
    const state = location.state as OfHistory;
    const open = () => {
        const xterm = terminals.get(shellId);
        if (!xterm) return;
        setText(textOf(xterm));
        xterm.blur(); // and with it goes the keyboard
        void navigate({ ...location }, { state: { ...state, terminalText: shellId } });
    };
    const close = () => {
        void navigate(-1);
        terminals.get(shellId)?.focus();
    };
    // After a reload the entry is still there, and the text is not.
    return { open, view: text !== "" && state?.terminalText === shellId && <CopyText text={text} onDone={close} /> };
}

function CopyText({ text, onDone }: { text: string; onDone: () => void }) {
    const t = useT();
    const at = useRef<HTMLPreElement>(null);
    useEffect(() => {
        if (at.current) at.current.scrollTop = at.current.scrollHeight;
    }, []);
    return (
        <div className="absolute inset-0 z-2 flex flex-col bg-main">
            <div className="flex h-10 shrink-0 items-center gap-2 border-b border-border pr-2 pl-4">
                <span className="mr-auto truncate text-text-secondary">{t("terminal:text.how")}</span>
                {canCopy() && (
                    <Button size="sm" variant="ghost" onClick={() => void copyText(text)}>
                        {t("terminal:text.copyAll")}
                    </Button>
                )}
                <Button size="sm" onClick={onDone}>
                    {t("terminal:text.done")}
                </Button>
            </div>
            <pre ref={at} data-testid="terminal-text" className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-2 font-mono text-sm/5 break-all whitespace-pre-wrap select-text">
                {text}
            </pre>
        </div>
    );
}

/** The screen, and the lines above it if there are any. What was too long for a line is one again. */
export function textOf({ buffer: { active } }: Pick<Terminal, "buffer">): string {
    let text = "";
    for (let y = 0; y < active.length; y++) {
        const line = active.getLine(y)!;
        text += (line.isWrapped ? "" : "\n") + line.translateToString(true);
    }
    return `${text.trim()}\n`;
}
