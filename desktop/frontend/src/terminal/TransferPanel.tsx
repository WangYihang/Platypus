import { type KeyboardEvent, useEffect, useLayoutEffect, useRef } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { formatBytes } from "@/lib/format";

import type { Transfer, TransferView } from "./transfer";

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
    const panel = useRef<HTMLDivElement | null>(null);
    const picker = useRef<HTMLInputElement | null>(null);

    // The panel takes the keyboard from its terminal, not from another
    // part of the page, and keeps it when a button goes away. No button
    // has the focus at first: keys typed ahead must not accept a file.
    useEffect(() => {
        const el = panel.current;
        const active = document.activeElement;
        if (active === document.body || el?.parentElement?.contains(active)) el?.focus();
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
            aria-label="File transfer"
            tabIndex={-1}
            onKeyDown={onKeyDown}
            className="absolute top-2 right-2 z-10 flex w-80 max-w-[calc(100%-1rem)] flex-col gap-3 rounded-md border border-border bg-popover p-3 text-sm text-popover-foreground shadow-md outline-none focus-visible:border-ring"
        >
            <Content view={view} />
            <div className="flex justify-end gap-2">
                <Button size="sm" variant="ghost" onClick={() => transfer.cancel()}>
                    Cancel
                </Button>
                {view.step === "offer" && (
                    <Button size="sm" onClick={() => transfer.accept(view.id)}>
                        Save
                    </Button>
                )}
                {view.step === "pick" && (
                    <>
                        <Button size="sm" onClick={() => picker.current?.click()}>
                            Choose files…
                        </Button>
                        <Input
                            ref={picker}
                            type="file"
                            multiple
                            className="hidden"
                            aria-label="Files to upload"
                            onChange={(e) => transfer.choose(view.id, Array.from(e.target.files ?? []))}
                        />
                    </>
                )}
            </div>
        </div>
    );
}

function Content({ view }: { view: TransferView }) {
    switch (view.step) {
        case "pick":
            return <p>The host is waiting for files.</p>;
        case "offer":
            return (
                <div className="flex flex-col gap-1">
                    <p className="break-words">
                        Save <strong className="font-medium">{view.name}</strong>
                        {view.size === null ? " (size unknown)" : ` (${formatBytes(view.size)})`}?
                    </p>
                    <p className="text-xs text-muted-foreground">
                        Other files sent by the same command are saved too, up to 1 GiB each.
                        {(view.size === null || view.size >= LARGE) && " The browser holds the file in memory until it is complete."}
                    </p>
                </div>
            );
        case "running":
            return <Progress view={view} />;
    }
}

function Progress({ view }: { view: Extract<TransferView, { step: "running" }> }) {
    const percent = view.size ? Math.min(100, Math.floor((view.done / view.size) * 100)) : null;
    return (
        <div className="flex flex-col gap-2">
            <p className="break-words">
                {view.upload ? "Uploading" : "Downloading"} <strong className="font-medium">{view.name}</strong>
            </p>
            {percent !== null && (
                <div
                    role="progressbar"
                    aria-label="Progress"
                    aria-valuenow={percent}
                    className="h-1.5 overflow-hidden rounded-full bg-border"
                >
                    <div className="h-full rounded-full bg-info" style={{ width: `${percent}%` }} />
                </div>
            )}
            <p className="text-xs text-muted-foreground tabular-nums">
                {formatBytes(view.done)}
                {view.size !== null && ` of ${formatBytes(view.size)}`}
            </p>
        </div>
    );
}
