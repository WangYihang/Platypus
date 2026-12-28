import { Container, TerminalSquare, Upload, X } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Suspense, useEffect, useState } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { pickFor } from "@/drop/pickers";
import { listRecordings } from "@/lib/api";
import { closeTerminal } from "@/lib/api/terminals";
import { cn } from "@/lib/cn";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { shellName } from "@/lib/terminalShells";
import { t, useT, withTexts } from "@/i18n";

import DockControls from "./DockControls";
import NewTerminalButton from "./NewTerminalButton";
import PanelTabs, { PanelDivider } from "./PanelTabs";
import ShellShare from "./ShellShare";
import ShellStrips from "./ShellStrips";
import { type ShellEntry, useTerminals } from "./terminals";
import { useHostActs } from "./useHostActs";

// xterm is large, and comes while the tab shows already.
const OpenTerminal = lazyPart(withTexts(() => import("./OpenTerminal"), "drop", "terminal", "transfers"));

// DockTabs are the open terminals, a tab for each.
export default function DockTabs({ toggle }: { toggle: () => void }) {
    const t = useT();
    const { shells, activeID, open: dockOpen, part, focus, activate, wake } = useTerminals();
    const end = useEnd();
    const [closing, setClosing] = useState<ShellEntry | null>(null);
    const active = shells.find((s) => s.id === activeID);
    const log = dockOpen && part === "log";
    const open = dockOpen && !log;
    useHostActs();
    useEffect(() => {
        if (open && active?.asleep) wake(active.id);
    }, [open, active, wake]);
    // A list of tabs may hold only tabs, so the buttons lie over their ends. In
    // the document those before the open tab come first: Tab goes from a tab to its own.
    const at = Math.max(0, shells.findIndex((s) => s.id === activeID));
    const closeButton = (s: ShellEntry, i: number) => (
        <Button
            key={s.id}
            variant="ghost"
            size="icon-xs"
            aria-label={t("terminal:closeOne", { name: s.label })}
            className="z-1 row-start-1 mr-1 self-center justify-self-end text-text-secondary"
            style={{ gridColumn: i + 1 }}
            onClick={() => (s.startedShell && !s.over ? setClosing(s) : end(s))}
        >
            <X className="size-3.5!" />
        </Button>
    );
    return (
        <Tabs
            value={activeID ?? ""}
            onValueChange={activate}
            // The arrow keys move along the tabs without taking the keyboard
            // into each terminal on the way.
            activationMode="manual"
            // Under the log they go on running.
            className={cn("min-h-0 flex-1 gap-0", log && "hidden")}
        >
            <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
                <PanelTabs />
                <PanelDivider />
                <div className="grid h-7 min-w-0 overflow-x-auto [scrollbar-width:none]" style={{ gridTemplateColumns: `repeat(${shells.length}, auto)` }}>
                    {shells.slice(0, at).map(closeButton)}
                    <TabsList
                        aria-label={t("terminal:terminals")}
                        className="col-span-full row-start-1 grid h-7 max-w-none grid-cols-subgrid gap-1 overflow-visible rounded-none border-0 p-0"
                    >
                        {shells.map((s) => (
                            <TabsTrigger key={s.id} value={s.id} onClick={() => activate(s.id)} className="pr-7 pl-2">
                                {s.container ? <Container /> : <TerminalSquare />}
                                {s.label}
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
                <NewTerminalButton active={active} />
                <span className="ml-auto truncate pr-1 text-xs text-text-secondary max-md:hidden">
                    {active && !active.over && <RecordingNote key={active.id} shell={active} />}
                </span>
                {active?.share && <ShellShare shell={active} share={active.share} />}
                {active && !active.over && !active.link && <UploadButton id={active.id} />}
                <DockControls toggle={toggle} />
            </div>
            <div className={cn("relative min-h-0 flex-1 border-t border-border bg-main", !open && "hidden")}>
                {shells.map((s) => (
                    <TabsContent
                        key={s.id}
                        value={s.id}
                        // Every terminal stays mounted: unmounting closes its
                        // connection.
                        forceMount
                        tabIndex={-1}
                        className="absolute inset-0 flex flex-col data-[state=inactive]:hidden"
                    >
                        <ShellStrips shell={s} shown={open && s.id === activeID} />
                        <div className="min-h-0 flex-1 px-4 py-3 md:px-8">
                            <Suspense fallback={<StateView state="loading" what={t("terminal:theTerminal")} />}>
                                {!s.asleep && <OpenTerminal shell={s} focus={open && s.id === activeID ? focus : 0} />}
                            </Suspense>
                        </div>
                    </TabsContent>
                ))}
            </div>
            <ConfirmDialog
                open={closing !== null}
                onOpenChange={(o) => !o && setClosing(null)}
                title={t("terminal:close.title", { name: closing?.label ?? "" })}
                description={t("terminal:close.description")}
                confirmLabel={t("terminal:close.confirm")}
                destructive
                onConfirm={() => closing && end(closing)}
            />
        </Tabs>
    );
}

/** Ends what runs in a tab, and closes it. */
function useEnd() {
    const closeShell = useTerminals((s) => s.closeShell);
    const client = useQueryClient();
    return (s: ShellEntry) => {
        closeShell(s.id);
        if (!s.terminal || s.over) return;
        closeTerminal(s.projectID, s.terminal).catch((e: unknown) => {
            toast.error(t("terminal:close.failed", { name: s.label }), { description: humanizeError(e) });
            void client.invalidateQueries({ queryKey: qk.terminals() }); // its tab comes back
        });
    };
}

// What the server said as the shell opened: turning recording on or off later
// does not change this session. An older server is asked for the setting.
function RecordingNote({ shell }: { shell: ShellEntry }) {
    const t = useT();
    const { data } = useQuery({
        queryKey: qk.recordingPolicy(shell.projectID, shell.id),
        queryFn: () => listRecordings(shell.projectID, { limit: 1 }),
        staleTime: Infinity,
        meta: NOT_OF_PAGE,
        enabled: shell.startedShell !== undefined && shell.recording === undefined,
    });
    if (shell.recording === "failed") return <span className="text-warning">{t("terminal:recordingFailed")}</span>;
    if (shell.recording) return shell.recording === "on" ? t("terminal:recorded") : t("terminal:notRecorded");
    if (data?.recording_enabled === undefined) return null;
    return data.recording_enabled ? t("terminal:recorded") : t("terminal:notRecorded");
}

function UploadButton({ id }: { id: string }) {
    const t = useT();
    return (
        <Button
            variant="ghost"
            size="icon-xs"
            className="size-7 text-text-secondary"
            aria-label={t("drop:button")}
            title={t("drop:button")}
            onClick={() => pickFor(id)}
        >
            <Upload className="size-3.5!" />
        </Button>
    );
}
