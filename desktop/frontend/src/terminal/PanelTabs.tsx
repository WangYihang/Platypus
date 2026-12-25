import type { KeyboardEvent } from "react";

import { Button } from "@/components/ui/button";
import { useShell } from "@/layout/ProjectShell";
import { cn } from "@/lib/cn";
import { useAccess } from "@/lib/useAccess";
import { useT } from "@/i18n";

import { type DockPart, useTerminals } from "./terminals";

const TEXT = { terminal: "layout:terminal.title", log: "layout:dock.log" } as const;

/** The parts of the dock: those that the user may use here, and what is open
 *  already, on any page. */
export function useDockParts(): DockPart[] {
    const { project } = useShell();
    const { can } = useAccess(project?.id);
    const { shells, open, part } = useTerminals();
    const log = can("plugins:read", "hosts:logs") || (open && part === "log");
    const terminal = can("hosts:exec") || shells.length > 0 || !log;
    return [...(terminal ? (["terminal"] as const) : []), ...(log ? (["log"] as const) : [])];
}

/** Shows a part of the dock. The log opens at its end. */
export function showPart(name: DockPart) {
    const { part, open, log, showPart: show, showLog } = useTerminals.getState();
    if (name === "terminal") show(name);
    else if (!open || part !== name) showLog({ host: log.host, channel: log.channel });
}

/** The names of the parts, before what the open one has in the same row. */
export default function PanelTabs() {
    const t = useT();
    const parts = useDockParts();
    const { part, open } = useTerminals();
    const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
        const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
        if (!step) return;
        e.preventDefault();
        const tabs = [...e.currentTarget.querySelectorAll("button")];
        tabs[(tabs.indexOf(document.activeElement as HTMLButtonElement) + step + tabs.length) % tabs.length]?.focus();
    };
    const first = parts.includes(part) ? part : parts[0];
    return (
        <div role="tablist" aria-label={t("layout:dock.parts")} onKeyDown={onKey} className="flex h-full shrink-0 items-center gap-1">
            {parts.map((name) => {
                const on = open && part === name;
                return (
                    <Button
                        key={name}
                        variant="ghost"
                        role="tab"
                        aria-selected={on}
                        tabIndex={name === first ? 0 : -1}
                        onClick={() => showPart(name)}
                        className={cn(
                            "h-full rounded-none border-x-0 border-y-2 border-t-transparent px-2 hover:bg-transparent dark:hover:bg-transparent",
                            on ? "border-b-text-primary text-text-primary" : "border-b-transparent text-text-secondary",
                        )}
                    >
                        {t(TEXT[name])}
                    </Button>
                );
            })}
        </div>
    );
}

export const PanelDivider = () => <span aria-hidden className="mx-1.5 h-4 w-px shrink-0 bg-border-strong" />;
