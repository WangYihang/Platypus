import { useSyncExternalStore } from "react";
import { toast } from "sonner";

import TransferPace from "@/components/TransferPace";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { getSession } from "@/lib/auth";
import { cn } from "@/lib/cn";
import { humanizeError } from "@/lib/humanizeError";
import { pickFile } from "@/lib/pickFile";
import { TERMINAL_STATUSES, type TransferItem, type TransferStatus } from "@/lib/transfers";
import { onSendersChange, senderOf, sendersVersion } from "@/lib/upload-senders";
import { type UploadPhase, canStartAgain, cancel, continueLeft, isLeft, startAgain, uploadPhase } from "@/lib/uploads";
import { useNow } from "@/lib/useNow";

// What the drawer and the transfers page both show of a transfer: its
// status, what it does right now, and the buttons for it.

/** Renders again when this page starts, pauses or ends an upload. */
export const useSenders = () => useSyncExternalStore(onSendersChange, sendersVersion);

const userId = () => getSession()?.user.id;

function usePhase(it: TransferItem): UploadPhase | undefined {
    useSenders();
    return uploadPhase(it, userId(), useNow(it.status === "running" && !!it.upload));
}

// canceled is "warning", so that it looks different from a failure.
const STATUS_TONES: Record<TransferStatus, "neutral" | "success" | "warning" | "danger" | "info"> = {
    pending: "neutral",
    running: "info",
    done: "success",
    failed: "danger",
    canceled: "warning",
};

// The server's status of all of these is "running".
const BADGES: Partial<Record<UploadPhase, string>> = {
    paused: "paused",
    "no-connection": "waiting",
    "no-host": "waiting",
    "target-changed": "waiting",
    left: "waiting",
    "left-complete": "waiting",
    "left-by-other": "waiting",
};

export function TransferBadge({ it }: { it: TransferItem }) {
    const phase = usePhase(it);
    const label = phase && BADGES[phase];
    return label ? <Badge tone="neutral">{label}</Badge> : <Badge tone={STATUS_TONES[it.status]}>{it.status}</Badge>;
}

const TEXTS: Partial<Record<UploadPhase, string>> = {
    pausing: "Pausing after this part",
    paused: "Paused",
    "no-connection": "Waiting for the connection",
    "no-host": "Waiting for the host",
    comparing: "Comparing the file with what was sent",
    finishing: "Checking the file on the host",
    "target-changed": "The file on the host changed meanwhile",
    left: "Choose the file again to continue",
    "left-complete": "All is sent, but not yet in its place",
    "left-by-other": "Waiting for its owner",
};

/** What the transfer does now: its speed, or what it waits for. */
export function TransferNow({ it }: { it: TransferItem }) {
    const phase = usePhase(it);
    const text = phase && TEXTS[phase];
    if (!text) return <TransferPace it={it} />;
    const until = new Date(it.upload!.expires_at).toLocaleDateString("en-GB", { day: "numeric", month: "short" });
    return (
        <span data-testid="transfer-now" className="flex min-h-lh flex-col">
            <span>
                {text}
                {isLeft(phase) && <span className="whitespace-nowrap"> · kept until {until}</span>}
            </span>
            {it.upload?.error && <span className="text-danger">{it.upload.error}</span>}
        </span>
    );
}

/** Runs what a button asks for, and says how it went. */
async function run(it: TransferItem, work: () => Promise<boolean | void>) {
    try {
        if (await work()) toast.success(`Uploaded ${it.upload?.file_name ?? it.paths[0].split("/").pop()}`);
    } catch (e) {
        toast.error(humanizeError(e));
    }
}

async function withFile(send: (file: File) => Promise<boolean>): Promise<boolean> {
    const file = await pickFile();
    return file ? send(file) : false;
}

interface Action {
    label: string;
    run: () => void;
}

function actionOf(it: TransferItem, phase: UploadPhase | undefined): Action | undefined {
    const sender = senderOf(it.id);
    switch (phase) {
        case "sending":
            return { label: "Pause", run: () => sender?.pause() };
        case "pausing":
        case "paused":
            return { label: "Continue", run: () => sender?.resume() };
        case "no-connection":
        case "no-host":
            return { label: "Try now", run: () => sender?.resume() };
        case "left":
            return { label: "Choose file", run: () => void run(it, () => withFile((f) => continueLeft(it, f))) };
        case "left-complete":
            return { label: "Finish", run: () => void run(it, () => continueLeft(it)) };
        case "target-changed":
            // The page that sends it asks by itself.
            if (sender || it.user_id !== userId()) return undefined;
            return { label: "Replace", run: () => void run(it, () => continueLeft(it)) };
        case undefined:
            if (!canStartAgain(it, userId())) return undefined;
            return { label: "Start again", run: () => void run(it, () => withFile((f) => startAgain(it, f))) };
        default:
            return undefined;
    }
}

export function TransferActions({ it, className }: { it: TransferItem; className?: string }) {
    const action = actionOf(it, usePhase(it));
    const ended = TERMINAL_STATUSES.has(it.status);
    if (!action && ended) return null;
    // Big enough for a finger on a phone.
    const look = { size: "xs", className: "max-md:h-11 max-md:px-4 max-md:text-sm" } as const;
    return (
        <span className={cn("flex gap-2 text-text-primary", className)}>
            {action && (
                <Button variant="outline" {...look} onClick={action.run}>
                    {action.label}
                </Button>
            )}
            {!ended && (
                <Button
                    variant="ghost"
                    {...look}
                    onClick={() =>
                        void cancel(it).catch((e) => toast.error(`Could not cancel: ${humanizeError(e)}`))
                    }
                >
                    Cancel
                </Button>
            )}
        </span>
    );
}

/** The transfers that move by themselves, not those that wait for a user. */
export function useMoving(rows: TransferItem[]): TransferItem[] {
    useSenders();
    const active = rows.filter((it) => !TERMINAL_STATUSES.has(it.status));
    const now = useNow(active.some((it) => it.upload));
    return active.filter((it) => {
        const phase = uploadPhase(it, userId(), now);
        return !isLeft(phase) && phase !== "paused";
    });
}
