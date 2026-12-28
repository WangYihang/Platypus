import { Upload } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, Suspense, useEffect, useState } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent } from "@/components/ui/tabs";
import { pickFor } from "@/drop/pickers";
import { listRecordings } from "@/lib/api";
import { closeTerminal } from "@/lib/api/terminals";
import { cn } from "@/lib/cn";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useIsPhone, useIsTouch } from "@/lib/useMediaQuery";
import { t, useT, withTexts } from "@/i18n";

import DockControls from "./DockControls";
import { useCopyText } from "./CopyText";
import KeyRow from "./KeyRow";
import NewTerminalButton from "./NewTerminalButton";
import PanelTabs, { PanelDivider } from "./PanelTabs";
import ShellShare from "./ShellShare";
import ShellStrips from "./ShellStrips";
import ShellTabs from "./ShellTabs";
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
    const phone = useIsPhone();
    // Two do not fit beside the rest there.
    const ownRow = phone && open && shells.length > 1;
    const tabs = <ShellTabs onClose={(s) => (s.startedShell && !s.over ? setClosing(s) : end(s))} />;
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
            <Bar active={active} toggle={toggle} spread={!phone || ownRow}>{!ownRow && tabs}</Bar>
            {ownRow && <div className="flex h-9 shrink-0 items-center border-t border-border px-2">{tabs}</div>}
            <div className={cn("relative min-h-0 flex-1 border-t border-border bg-main", !open && "hidden")}>
                {shells.map((s) => <Pane key={s.id} shell={s} focus={open && s.id === activeID ? focus : 0} shown={open && s.id === activeID} />)}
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

/** The names of the parts, then the tabs, then what one can do. spread: that is at the end of the row. */
function Bar({ active, toggle, spread, children }: { active: ShellEntry | undefined; toggle: () => void; spread: boolean; children: ReactNode }) {
    const above = useNoteAbove();
    const runs = active && !active.over ? active : undefined;
    return (
        <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
            <PanelTabs />
            <PanelDivider />
            {children}
            <NewTerminalButton active={active} />
            <span className={cn("truncate text-xs text-text-secondary md:pr-1", spread && "ml-auto")}>
                {!above && runs && <RecordingNote key={runs.id} shell={runs} />}
            </span>
            {active?.share && <ShellShare shell={active} share={active.share} />}
            {runs && !runs.link && <UploadButton id={runs.id} />}
            <DockControls toggle={toggle} />
        </div>
    );
}

/** Whether the note about recording has a line above the terminal, and no room in the bar. */
function useNoteAbove() {
    const phone = useIsPhone();
    return useIsTouch() || phone;
}

/** A terminal, with what is above and below it. */
function Pane({ shell, focus, shown }: { shell: ShellEntry; focus: number; shown: boolean }) {
    const t = useT();
    const above = useNoteAbove();
    const touch = useIsTouch();
    const text = useCopyText(shell.id);
    return (
        <TabsContent
            value={shell.id}
            // Every terminal stays mounted: unmounting closes its connection.
            forceMount
            tabIndex={-1}
            className="absolute inset-0 flex flex-col data-[state=inactive]:hidden"
        >
            <ShellStrips shell={shell} shown={shown} />
            {/* Within the space above the terminal, so it takes no line of it. */}
            {above && (
                <div className="flex h-5 shrink-0 items-center gap-3 px-4 text-xs text-text-secondary md:px-8">
                    <span className="truncate">{!shell.over && <RecordingNote shell={shell} />}</span>
                    {touch && !shell.asleep && (
                        <Button variant="link" className="relative ml-auto h-5 p-0 text-xs font-normal text-text-primary after:absolute after:-inset-2" onClick={text.open}>
                            {t("terminal:text.select")}
                        </Button>
                    )}
                </div>
            )}
            <div className={cn("min-h-0 flex-1 px-4 pb-1 md:px-8", !above && "md:py-3")}>
                <Suspense fallback={<StateView state="loading" what={t("terminal:theTerminal")} />}>
                    {!shell.asleep && <OpenTerminal shell={shell} focus={focus} />}
                </Suspense>
            </div>
            {touch && !shell.over && <KeyRow shellId={shell.id} />}
            {text.view}
        </TabsContent>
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
