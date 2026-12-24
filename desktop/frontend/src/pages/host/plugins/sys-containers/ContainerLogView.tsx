import { memo, useLayoutEffect, useMemo, useRef, useState } from "react";
import { RotateCw } from "lucide-react";

import CopyButton from "@/components/CopyButton";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { locale, useT } from "@/i18n";
import type { Container } from "@/lib/api";
import { cn } from "@/lib/cn";

import { useHostContext } from "../../HostContext";
import { type LogLine, MAX_LINES, useContainerLog } from "./containerLog";

const COUNTS = [200, 1_000, MAX_LINES];

export default function ContainerLogView({ projectID, hostID, container }: { projectID: string; hostID: string; container: Container }) {
    const t = useT();
    const online = useHostContext().live;
    const [count, setCount] = useState(COUNTS[0]!);
    const [live, setLive] = useState(container.state === "running");
    const [find, setFind] = useState("");
    const query = useContainerLog(projectID, hostID, container.id, count, live && online);
    const log = query.data;
    const all = log?.lines;
    const lines = useMemo(() => {
        const text = find.trim().toLowerCase();
        return text ? (all ?? []).filter((l) => l.text.toLowerCase().includes(text)) : (all ?? []);
    }, [all, find]);
    const notes = log ? (["tooLarge", "incomplete", "skipped"] as const).filter((note) => log[note]) : [];
    return (
        <>
            <Toolbar
                search={{ value: find, onChange: setFind, placeholder: t("collected:containers.logs.find") }}
                count={find.trim() && all ? t("collected:containers.logs.found", { n: lines.length, all: all.length }) : undefined}
                actions={
                    <>
                        {!live && (
                            <Button size="icon-sm" variant="outline" aria-label={t("collected:containers.logs.read")} title={t("collected:containers.logs.read")} loading={query.isFetching} onClick={() => void query.refetch()}>
                                <RotateCw />
                            </Button>
                        )}
                        <CopyButton text={lines.map((l) => `${l.time} ${l.text}`).join("\n")} />
                    </>
                }
            >
                <OptionSelect
                    size="sm"
                    aria-label={t("collected:containers.logs.howMany")}
                    value={String(count)}
                    onChange={(v) => setCount(Number(v))}
                    options={COUNTS.map((n) => ({ value: String(n), label: t("collected:containers.logs.lines", { count: n }) }))}
                />
                <label className="flex items-center gap-2 text-sm">
                    <Switch size="sm" checked={live} onCheckedChange={setLive} />
                    {t("collected:containers.logs.live")}
                </label>
            </Toolbar>
            {log && <InlineError error={query.error} onRetry={query.refetch} />}
            {notes.length > 0 && (
                <Alert>
                    {notes.map((note) => (
                        <div key={note}>{t(`collected:containers.logs.${note}`)}</div>
                    ))}
                </Alert>
            )}
            {!log ? (
                <div className="grow">
                    <StateView state="loading" what={t("collected:containers.logs.what")} error={query.error} onRetry={query.refetch} />
                </div>
            ) : lines.length === 0 ? (
                <div className="grow">
                    <StateView state="empty" title={t(log.lines.length ? "collected:containers.logs.noneFound" : "collected:containers.logs.none")} />
                </div>
            ) : (
                <Lines lines={lines} />
            )}
            <div className="text-xs text-text-secondary">
                <p>{t("collected:containers.logs.about")}</p>
                <p>{t("collected:containers.logs.secrets")}</p>
            </div>
        </>
    );
}

const dayOf = (time: string) => new Date(time).toLocaleDateString(locale());

// Lines stays at the end while new lines come, unless the reader scrolled up.
function Lines({ lines }: { lines: readonly LogLine[] }) {
    const t = useT();
    const box = useRef<HTMLDivElement>(null);
    const atEnd = useRef(true);
    useLayoutEffect(() => {
        if (box.current && atEnd.current) box.current.scrollTop = box.current.scrollHeight;
    });
    return (
        <div
            ref={box}
            role="log"
            // A screen reader would read every line of a busy log.
            aria-live="off"
            aria-label={t("collected:containers.actions.logs")}
            tabIndex={0}
            className="min-h-0 grow overflow-y-auto rounded-md border bg-surface py-2 font-mono text-xs"
            onScroll={(e) => {
                const { scrollHeight, scrollTop, clientHeight } = e.currentTarget;
                atEnd.current = scrollHeight - scrollTop - clientHeight < 24;
            }}
        >
            {lines.map((l, i) => {
                const day = dayOf(l.time);
                return <Row key={l.no} line={l} day={i === 0 || day !== dayOf(lines[i - 1]!.time) ? day : undefined} />;
            })}
        </div>
    );
}

const clock = (time: string) => {
    const at = new Date(time);
    return `${at.toLocaleTimeString("en-GB")}.${String(at.getMilliseconds()).padStart(3, "0")}`;
};

const Row = memo(function Row({ line, day }: { line: LogLine; day?: string }) {
    const t = useT();
    return (
        <>
            {day && <div className="px-3 py-1 font-sans text-text-muted">{day}</div>}
            <div
                title={line.stderr ? t("collected:containers.logs.stderr") : undefined}
                className={cn("border-l-2 px-3 py-px whitespace-pre-wrap wrap-anywhere", line.stderr ? "border-text-muted" : "border-transparent")}
            >
                <time dateTime={line.time} title={line.time} className="mr-2 text-text-muted select-none">
                    {clock(line.time)}
                </time>
                {line.text}
                {line.cut && <span className="ml-1 text-text-muted">{t("collected:containers.logs.cut")}</span>}
            </div>
        </>
    );
});
