import { useState, useSyncExternalStore } from "react";
import { CircleAlert, CircleCheck, Clock, Minus, Upload } from "lucide-react";

import CheckboxLabel from "@/components/CheckboxLabel";
import CopyButton from "@/components/CopyButton";
import CornerPanel from "@/components/CornerPanel";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

import { type DropRun, type Question, type Row, pathIn } from "./run";

// More rows than these do not help while files go one after another.
const SHORT = 6;
const FAILED = 50;

/** RunPanel shows the files of one drop on their way, and asks about names that exist. */
export default function RunPanel({ run, onClose, onLeave }: { run: DropRun; onClose: () => void; onLeave: () => void }) {
    const t = useT();
    const { rows, question, ended } = useSyncExternalStore(run.follow, run.current);
    const { folder, windows } = run.target;
    const done = rows.filter((r) => r.state === "done").length;
    const only = rows.length === 1 ? rows[0]!.name : undefined;
    return (
        <CornerPanel
            label={t("drop:button")}
            step={question ? `ask ${question.path}` : "run"}
            asks={!!question}
            onCancel={ended ? onClose : () => run.cancel()}
            onLeave={onLeave}
        >
            {question ? (
                <Exists key={question.path} q={question} />
            ) : (
                <>
                    <p role="status" className="font-medium break-words">
                        {ended && done < rows.length ? (
                            t("drop:ended", { done, n: rows.length })
                        ) : (
                            <Trans k={ended ? "drop:done" : "drop:running"} values={{ folder }} parts={{ path: <span className="font-mono break-all" /> }} />
                        )}
                    </p>
                    <Rows rows={rows} done={done} />
                    {run.empty > 0 && <p className="text-xs text-muted-foreground">{t("drop:leftOut", { count: run.empty })}</p>}
                    <div className="flex justify-end gap-2">
                        {ended && done > 0 && <CopyButton text={only ? pathIn(folder, only, windows) : folder} label={t("drop:copyPath")} />}
                        <Button size="sm" variant={ended ? "outline" : "ghost"} onClick={ended ? onClose : () => run.cancel()}>
                            {ended ? t("drop:close") : t("common:actions.cancel")}
                        </Button>
                    </div>
                </>
            )}
        </CornerPanel>
    );
}

function Rows({ rows, done }: { rows: readonly Row[]; done: number }) {
    const t = useT();
    const short = rows.length <= SHORT;
    const waiting = rows.filter((r) => r.state === "waiting").length;
    const shown = short ? rows : [...rows.filter((r) => r.state === "failed").slice(0, FAILED), ...rows.filter((r) => r.state === "sending")];
    return (
        <div className="flex max-h-48 flex-col gap-1.5 overflow-y-auto text-xs">
            {!short && done > 0 && <p className="text-muted-foreground">{t("drop:uploadedMany", { count: done })}</p>}
            {shown.map((r) => (
                <OneRow key={r.name} row={r} />
            ))}
            {!short && waiting > 0 && <p className="text-muted-foreground">{t("drop:more", { count: waiting })}</p>}
        </div>
    );
}

function OneRow({ row }: { row: Row }) {
    const t = useT();
    const { name, size, state, received, error } = row;
    const percent = size ? Math.min(100, Math.floor((received / size) * 100)) : 0;
    const texts = {
        waiting: t("drop:state.waiting"),
        skipped: t("drop:state.skipped"),
        canceled: t("drop:state.canceled"),
        failed: "",
        done: formatBytes(size),
        sending: received >= size ? t("drop:state.checking") : t("drop:progress", { done: formatBytes(received), size: formatBytes(size) }),
    };
    return (
        <div className="flex flex-col gap-1">
            <div className="flex items-center gap-2">
                <StateIcon state={state} />
                <span className="min-w-0 flex-1 truncate" title={name}>
                    {name}
                </span>
                <span className="shrink-0 text-muted-foreground tabular-nums">{texts[state]}</span>
            </div>
            {state === "sending" && (
                <div role="progressbar" aria-label={t("common:column.progress")} aria-valuenow={percent} className="h-1 overflow-hidden rounded-full bg-border">
                    <div className="h-full rounded-full bg-info" style={{ width: `${percent}%` }} />
                </div>
            )}
            {error && <p className="break-words text-danger">{error}</p>}
        </div>
    );
}

function StateIcon({ state }: { state: Row["state"] }) {
    const size = "size-3.5 shrink-0";
    switch (state) {
        case "done":
            return <CircleCheck className={`${size} text-success`} aria-hidden />;
        case "failed":
            return <CircleAlert className={`${size} text-danger`} aria-hidden />;
        case "sending":
            return <Upload className={`${size} text-info`} aria-hidden />;
        case "waiting":
            return <Clock className={`${size} text-muted-foreground`} aria-hidden />;
        default:
            return <Minus className={`${size} text-muted-foreground`} aria-hidden />;
    }
}

function Exists({ q }: { q: Question }) {
    const t = useT();
    const [all, setAll] = useState(false);
    return (
        <>
            <div className="flex flex-col gap-1">
                <p className="font-medium break-all">{t("drop:exists", { name: q.path.split(/[\\/]/).pop()! })}</p>
                <p className="text-xs text-muted-foreground">
                    {q.target ? (
                        <Trans k="drop:existsText" values={{ size: formatBytes(q.target.size) }} parts={{ time: <RelativeTime value={q.target.modified_at} /> }} />
                    ) : (
                        t("drop:existsPlain")
                    )}
                </p>
                <p className="font-mono text-xs break-all text-muted-foreground">{q.target?.link_to ?? q.path}</p>
            </div>
            {q.left > 0 && (
                <CheckboxLabel checked={all} onChange={setAll}>
                    {t("drop:same", { count: q.left })}
                </CheckboxLabel>
            )}
            <div className="flex justify-end gap-2">
                <Button size="sm" variant="outline" onClick={() => q.answer(false, all)}>
                    {t("drop:skip")}
                </Button>
                <Button size="sm" variant="destructive" onClick={() => q.answer(true, all)}>
                    {t("drop:replace")}
                </Button>
            </div>
        </>
    );
}
