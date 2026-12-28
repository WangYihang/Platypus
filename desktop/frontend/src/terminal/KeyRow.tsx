import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from "lucide-react";
import { type ReactNode, useEffect, useRef } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { readText } from "@/lib/clipboard";
import { cn } from "@/lib/cn";

import { type Held, terminals, useTouchKeys, withHeld } from "./touchKeys";

// i18n-ignore: what is on the keys of every keyboard
const KEYS = { esc: "Esc", tab: "Tab", ctrl: "Ctrl", shift: "Shift", alt: "Alt" };

const REPEAT_AFTER_MS = 400;
const REPEAT_MS = 60;

/** The keys that the keyboard of a phone does not have. */
export default function KeyRow({ shellId }: { shellId: string }) {
    const t = useT();
    const { held, toggle } = useTouchKeys();
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
    const stop = () => clearTimeout(timer.current);
    useEffect(() => () => clearTimeout(timer.current), []);
    const type = (data: string) => terminals.get(shellId)?.input(data);
    const arrow = (letter: string) => {
        const data = withHeld(`\x1b${terminals.get(shellId)?.modes.applicationCursorKeysMode ? "O" : "["}${letter}`);
        const again = (after: number) => {
            type(data);
            timer.current = setTimeout(again, after, REPEAT_MS);
        };
        stop();
        again(REPEAT_AFTER_MS);
    };
    const paste = () => {
        const read = async () => terminals.get(shellId)?.paste(await readText());
        read().catch(() => toast.error(t("terminal:keys.pasteFailed")));
    };
    const typing = (text: string) => <Key key={text} label={text} onPress={() => type(text)} />;
    const holding = (which: Held) => <Key label={KEYS[which]} on={held[which]} onPress={() => toggle(which)} />;
    return (
        <div
            role="toolbar"
            aria-label={t("terminal:keys.label")}
            // The terminal keeps the focus, and with it the keyboard of the phone stays.
            onMouseDown={(e) => e.preventDefault()}
            className="grid shrink-0 grid-cols-7 gap-px border-t border-border bg-border"
        >
            <Key label={KEYS.esc} onPress={() => type("\x1b")} />
            <Key label={KEYS.tab} onPress={() => type("\t")} />
            {["|", "/", "~"].map(typing)}
            <Key label={<ArrowUp />} name={t("terminal:keys.up")} onPress={() => arrow("A")} onLeave={stop} />
            <Key label={t("terminal:keys.paste")} onClick={paste} />
            {holding("ctrl")}
            {holding("shift")}
            {holding("alt")}
            {typing("-")}
            <Key label={<ArrowLeft />} name={t("terminal:keys.left")} onPress={() => arrow("D")} onLeave={stop} />
            <Key label={<ArrowDown />} name={t("terminal:keys.down")} onPress={() => arrow("B")} onLeave={stop} />
            <Key label={<ArrowRight />} name={t("terminal:keys.right")} onPress={() => arrow("C")} onLeave={stop} />
        </div>
    );
}

interface KeyProps {
    label: ReactNode;
    /** Of a label that is a picture. */
    name?: string;
    /** Of a key that holds: whether it does. */
    on?: boolean;
    onPress?: () => void;
    onLeave?: () => void;
    /** In place of onPress, where the browser wants a whole tap: before it reads the clipboard. */
    onClick?: () => void;
}

function Key({ label, name, on, onPress, onLeave, onClick }: KeyProps) {
    return (
        <Button
            variant="ghost"
            tabIndex={-1}
            aria-label={name}
            aria-pressed={on}
            className={cn(
                "h-10 touch-none rounded-none bg-rail px-0 text-sm font-normal text-text-primary select-none hover:bg-rail active:bg-accent",
                on && "bg-primary font-medium text-primary-foreground hover:bg-primary hover:text-primary-foreground active:bg-primary",
            )}
            onPointerDown={onPress}
            onPointerUp={onLeave}
            onPointerCancel={onLeave}
            onContextMenu={(e) => e.preventDefault()}
            onClick={onClick}
        >
            {label}
        </Button>
    );
}
