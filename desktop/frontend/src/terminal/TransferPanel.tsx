import { type KeyboardEvent, useEffect, useLayoutEffect, useRef } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { formatBytes } from "@/lib/format";

import type { Transfer, TransferView } from "./transfer";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// From this size on, and when it is not known, the offer says where the
// browser keeps the file. The server's largeFile.
const LARGE = 1 << 30;

interface Props {
    view: TransferView;
    transfer: Transfer;
    // Takes the keyboard back at the end, if the panel had it.
    onLeave: () => void;
}

// TransferPanel asks about a transfer with sz or rz and shows its
// progress, over the corner of its terminal.
export default function TransferPanel({ view, transfer, onLeave }: Props) {
    const t = useT();
    const panel = useRef<HTMLDivElement | null>(null);
    const picker = useRef<HTMLInputElement | null>(null);

    // The panel takes the keyboard from its terminal, not from another
    // part of the page, and keeps it when a button goes away. No button
    // has the focus at first: keys typed ahead must not accept a file.
    useEffect(() => {
        const el = panel.current;
        const active = document.activeElement;
        if (active === document.body || el?.parentElement?.contains(active)) el?.focus();
        // A new step may have taken the button with the focus away.
        // oxlint-disable-next-line react/exhaustive-effect-dependencies
    }, [view.step]);

    // A layout effect ends while the panel is still in the page.
    const leave = useRef(onLeave);
    useLayoutEffect(() => {
        const el = panel.current;
        const onEnd = leave.current;
        return () => {
            if (el?.contains(document.activeElement)) onEnd();
        };
    }, []);

    const onKeyDown = (e: KeyboardEvent) => {
        const ctrlC = e.ctrlKey && e.key === "c" && !window.getSelection()?.toString();
        if (e.key !== "Escape" && !ctrlC) return;
        e.preventDefault();
        e.stopPropagation();
        transfer.cancel();
    };

    return (
        <div
            ref={panel}
            role="dialog"
            aria-label={t("terminal:transfer.title")}
            tabIndex={-1}
            onKeyDown={onKeyDown}
            className="absolute top-2 right-2 z-10 flex w-80 max-w-[calc(100%-1rem)] flex-col gap-3 rounded-md border border-border bg-popover p-3 text-sm text-popover-foreground shadow-md outline-none focus-visible:border-ring"
        >
            <Content view={view} />
            <div className="flex justify-end gap-2">
                <Button size="sm" variant="ghost" onClick={() => transfer.cancel()}>
                    {t("common:actions.cancel")}
                </Button>
                {view.step === "offer" && (
                    <Button size="sm" onClick={() => transfer.accept(view.id)}>
                        {t("common:actions.save")}
                    </Button>
                )}
                {view.step === "pick" && (
                    <>
                        <Button size="sm" onClick={() => picker.current?.click()}>
                            {t("terminal:transfer.choose")}
                        </Button>
                        <Input
                            ref={picker}
                            type="file"
                            multiple
                            className="hidden"
                            aria-label={t("terminal:transfer.files")}
                            onChange={(e) => transfer.choose(view.id, Array.from(e.target.files ?? []))}
                        />
                    </>
                )}
            </div>
        </div>
    );
}

function Content({ view }: { view: TransferView }) {
    const t = useT();
    switch (view.step) {
        case "pick":
            return <p>{t("terminal:transfer.waiting")}</p>;
        case "offer":
            return (
                <div className="flex flex-col gap-1">
                    <p className="break-words">
                        <Trans
                            k={view.size === null ? "terminal:transfer.offerUnknown" : "terminal:transfer.offer"}
                            values={{ name: view.name, size: formatBytes(view.size ?? 0) }}
                            parts={{ strong: <strong className="font-medium" /> }}
                        />
                    </p>
                    <p className="text-xs text-muted-foreground">
                        {t("terminal:transfer.others")}
                        {(view.size === null || view.size >= LARGE) && t("common:space") + t("terminal:transfer.inMemory")}
                    </p>
                </div>
            );
        case "running":
            return <Progress view={view} />;
    }
}

function Progress({ view }: { view: Extract<TransferView, { step: "running" }> }) {
    const t = useT();
    const percent = view.size ? Math.min(100, Math.floor((view.done / view.size) * 100)) : null;
    return (
        <div className="flex flex-col gap-2">
            <p className="break-words">
                <Trans
                    k={view.upload ? "terminal:transfer.uploading" : "terminal:transfer.downloading"}
                    values={{ name: view.name }}
                    parts={{ strong: <strong className="font-medium" /> }}
                />
            </p>
            {percent !== null && (
                <div
                    role="progressbar"
                    aria-label={t("common:column.progress")}
                    aria-valuenow={percent}
                    className="h-1.5 overflow-hidden rounded-full bg-border"
                >
                    <div className="h-full rounded-full bg-info" style={{ width: `${percent}%` }} />
                </div>
            )}
            <p className="text-xs text-muted-foreground tabular-nums">
                {view.size === null
                    ? formatBytes(view.done)
                    : t("terminal:transfer.progress", { done: formatBytes(view.done), size: formatBytes(view.size) })}
            </p>
        </div>
    );
}
