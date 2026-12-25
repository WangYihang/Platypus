import { ChevronDown, ChevronUp, Container, Maximize2, Minimize2, TerminalSquare, Upload, X } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { Suspense, useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { pickFor } from "@/drop/pickers";
import { listRecordings } from "@/lib/api";
import { cn } from "@/lib/cn";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { keyLabel } from "@/lib/shortcuts";
import { shellName } from "@/lib/terminalShells";
import { useT, withTexts } from "@/i18n";

import NewTerminalButton from "./NewTerminalButton";
import ShellShare from "./ShellShare";
import ShellStrips from "./ShellStrips";
import { type ShellEntry, useTerminals } from "./terminals";
import { useHostActs } from "./useHostActs";

// xterm is large, and comes while the tab shows already.
const OpenTerminal = lazyPart(withTexts(() => import("./OpenTerminal"), "drop", "terminal", "transfers"));

// DockTabs are the open terminals, a tab for each.
export default function DockTabs({ toggle }: { toggle: () => void }) {
    const t = useT();
    const { shells, activeID, open, maximized, focus, activate, closeShell } = useTerminals();
    const [closing, setClosing] = useState<ShellEntry | null>(null);
    const active = shells.find((s) => s.id === activeID);
    useHostActs();
    return (
        <Tabs
            value={activeID ?? ""}
            onValueChange={activate}
            // The arrow keys move along the tabs without taking the keyboard
            // into each terminal on the way.
            activationMode="manual"
            className="min-h-0 flex-1 gap-0"
        >
            <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
                <TabsList aria-label={t("terminal:terminals")} className="h-9 min-w-0 gap-0 rounded-none border-0 p-0">
                    {shells.map((s) => (
                        <span key={s.id} role="presentation" className="flex h-full shrink-0 items-center border-b-2 border-transparent pr-1 has-data-[state=active]:border-text-primary">
                            <TabsTrigger
                                value={s.id}
                                onClick={() => activate(s.id)}
                                className="rounded-none px-2 data-[state=active]:bg-transparent"
                            >
                                {s.container ? <Container /> : <TerminalSquare />}
                                {s.label}
                                {s.startedShell && (
                                    <span
                                        data-testid="terminal-started-shell"
                                        title={t("terminal:startedShell", { shell: s.startedShell, asked: s.shell || t("terminal:hostDefault") })}
                                        className="font-mono text-xs text-text-secondary"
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
                            <Button
                                variant="ghost"
                                size="icon-xs"
                                aria-label={t("terminal:closeOne", { name: s.label })}
                                className="text-text-secondary"
                                onClick={() => (s.startedShell ? setClosing(s) : closeShell(s.id))}
                            >
                                <X className="size-3.5!" />
                            </Button>
                        </span>
                    ))}
                </TabsList>
                <NewTerminalButton active={active} />
                <span className="ml-auto truncate pr-1 text-xs text-text-secondary max-md:hidden">
                    {active && <RecordingNote key={active.id} shell={active} />}
                </span>
                {active?.share && <ShellShare shell={active} share={active.share} />}
                {active && <UploadButton id={active.id} />}
                <DockControls open={open} maximized={maximized} toggle={toggle} />
            </div>
            <div className={cn("relative min-h-0 flex-1 border-t border-border bg-main", !open && "hidden")}>
                {shells.map((s) => (
                    <TabsContent
                        key={s.id}
                        value={s.id}
                        // Every terminal stays mounted: unmounting closes its
                        // connection and ends what runs in it.
                        forceMount
                        tabIndex={-1}
                        className="absolute inset-0 flex flex-col data-[state=inactive]:hidden"
                    >
                        <ShellStrips shell={s} shown={open && s.id === activeID} />
                        <div className="min-h-0 flex-1 px-4 py-3 md:px-8">
                            <Suspense fallback={<StateView state="loading" what={t("terminal:theTerminal")} />}>
                                <OpenTerminal shell={s} focus={open && s.id === activeID ? focus : 0} />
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
                onConfirm={() => closing && closeShell(closing.id)}
            />
        </Tabs>
    );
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

function DockControls({ open, maximized, toggle }: { open: boolean; maximized: boolean; toggle: () => void }) {
    const t = useT();
    const setMaximized = useTerminals((s) => s.setMaximized);
    const Size = maximized ? Minimize2 : Maximize2;
    const Arrow = open ? ChevronDown : ChevronUp;
    const keys = keyLabel("general.terminal");
    return (
        <>
            <Button
                variant="ghost"
                size="icon-xs"
                className="size-7 text-text-secondary"
                aria-label={maximized ? t("terminal:restoreLong") : t("terminal:maximizeLong")}
                title={maximized ? t("terminal:restore") : t("terminal:maximize")}
                onClick={() => setMaximized(!maximized)}
            >
                <Size className="size-3.5!" />
            </Button>
            <Button
                variant="ghost"
                size="icon-xs"
                className="size-7 text-text-secondary"
                aria-expanded={open}
                aria-label={open ? t("terminal:collapseLong") : t("terminal:expandLong")}
                title={open ? t("terminal:collapse", { keys }) : t("terminal:expand", { keys })}
                onClick={toggle}
            >
                <Arrow className="size-4!" />
            </Button>
        </>
    );
}
