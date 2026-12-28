import { Container, TerminalSquare, X } from "lucide-react";
import { useEffect, useRef } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useT } from "@/i18n";
import { shellName } from "@/lib/terminalShells";

import { type ShellEntry, useTerminals } from "./terminals";

/** A tab for each terminal, with its x. The open one is always in sight. */
export default function ShellTabs({ onClose }: { onClose: (shell: ShellEntry) => void }) {
    const t = useT();
    const { shells, activeID, activate } = useTerminals();
    const strip = useRef<HTMLDivElement>(null);
    // A list of tabs may hold only tabs, so the buttons lie over their ends. In
    // the document those before the open tab come first: Tab goes from a tab to its own.
    const at = Math.max(0, shells.findIndex((s) => s.id === activeID));
    // Also as a name gets longer once its shell has started.
    useEffect(() => {
        if (shells.some((s) => s.id === activeID)) {
            strip.current?.querySelector("[role=tab][data-state=active]")?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
        }
    }, [activeID, shells]);
    const closeButton = (s: ShellEntry, i: number) => (
        <Button
            key={s.id}
            variant="ghost"
            size="icon-xs"
            aria-label={t("terminal:closeOne", { name: s.label })}
            className="z-1 row-start-1 mr-1 self-center justify-self-end text-text-secondary"
            style={{ gridColumn: i + 1 }}
            onClick={() => onClose(s)}
        >
            <X className="size-3.5!" />
        </Button>
    );
    return (
        <div ref={strip} className="grid h-7 min-w-0 overflow-x-auto [scrollbar-width:none]" style={{ gridTemplateColumns: shells.length === 1 ? "minmax(0, auto)" : `repeat(${shells.length}, auto)` }}>
            {shells.slice(0, at).map(closeButton)}
            <TabsList
                aria-label={t("terminal:terminals")}
                className="col-span-full row-start-1 grid h-7 max-w-none grid-cols-subgrid gap-1 overflow-visible rounded-none border-0 p-0"
            >
                {shells.map((s) => (
                    <TabsTrigger key={s.id} value={s.id} onClick={() => activate(s.id)} className="min-w-0 pr-7 pl-2">
                        {s.container ? <Container /> : <TerminalSquare />}
                        <span className="truncate max-md:max-w-48">{s.label}</span>
                        {s.startedShell && (
                            <span
                                data-testid="terminal-started-shell"
                                title={t("terminal:startedShell", { shell: s.startedShell, asked: s.shell || t("terminal:hostDefault") })}
                                className="font-mono text-xs text-text-secondary max-md:hidden"
                            >
                                {shellName(s.startedShell)}
                            </span>
                        )}
                        {s.hostUser && (
                            <Badge tone="neutral" className="font-mono" title={t("terminal:hostUser", { user: s.hostUser })}>
                                {s.hostUser}
                            </Badge>
                        )}
                    </TabsTrigger>
                ))}
            </TabsList>
            {shells.slice(at).map((s, i) => closeButton(s, at + i))}
        </div>
    );
}
