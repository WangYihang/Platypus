import { type RefObject, useEffect, useRef, useState } from "react";

import { type Restore, type RestoreUpload, cancelRestore, confirmRestore, getRestore, sendParts, startRestore, unlockRestore } from "@/lib/api/restore";
import { ApiError, statusOf } from "@/lib/apiError";
import { InvalidCredentialsError, probeServer } from "@/lib/auth";
import { wait } from "@/lib/retryWait";

const POLL_MS = 1_000;
// A restored server may have a certificate that the browser does not accept yet.
const SLOW_MS = 20_000;

export type RestoreView =
    | { step: "form"; wrongSecret?: boolean; error?: unknown }
    | { step: "uploading"; sent: number; size: number; waiting: boolean; wrongPassword?: boolean }
    | { step: "checking" }
    | { step: "ready"; restore: Restore }
    | { step: "restoring"; slow: boolean }
    | { step: "done" }
    /** `ended`: the server no longer knows the upload. `restarted`: it tried and started again. */
    | { step: "failed"; restore?: Restore; error?: unknown; ended?: boolean; restarted?: boolean };

/** useRestore takes a backup from the form to the restored server. */
export function useRestore(server: string) {
    const [view, setView] = useState<RestoreView>({ step: "form" });
    const upload = useRef<RestoreUpload>(undefined);
    const stop = useRef<AbortController>(undefined);

    useEffect(() => () => leave(upload, stop), []);

    /** run shows whatever goes wrong in work, unless the user left. */
    async function run(work: (signal: AbortSignal) => Promise<void>) {
        const { signal } = (stop.current = new AbortController());
        try {
            await work(signal);
        } catch (error) {
            if (signal.aborted) return;
            setView({ step: "failed", error, ended: upload.current && statusOf(error) === 404 });
        }
    }

    /** send uploads what is missing until the server has checked all of it. */
    async function send(up: RestoreUpload, until: number, signal: AbortSignal): Promise<Restore> {
        const show = (part: { sent?: number; waiting?: boolean }) => {
            if (signal.aborted) return;
            setView((v) => ({ sent: 0, waiting: false, ...(v.step === "uploading" && v), step: "uploading", size: up.file.size, ...part }));
        };
        show({});
        return sendParts(up, { until, signal, onProgress: (sent) => show({ sent }), onWaiting: (waiting) => show({ waiting }) });
    }

    async function goOn(up: RestoreUpload, password: string, signal: AbortSignal) {
        let now = await unlockRestore(up, password);
        if (signal.aborted) return;
        if (now.problem === "wrong_password") {
            setView({ step: "uploading", sent: now.received, size: now.size, waiting: false, wrongPassword: true });
            return;
        }
        if (now.state === "uploading") now = await send(up, up.file.size, signal);
        while (now.state === "checking") {
            setView({ step: "checking" });
            await wait(POLL_MS, signal);
            now = await getRestore(up, signal).catch((e: unknown) => unlessGone(e, now));
        }
        setView({ step: now.state === "ready" ? "ready" : "failed", restore: now });
    }

    const start = (secret: string, file: File, password: string) =>
        run(async (signal) => {
            try {
                upload.current = await startRestore(server, secret, file);
            } catch (error) {
                setView({ step: "form", wrongSecret: error instanceof InvalidCredentialsError, error });
                return;
            }
            const up = upload.current;
            await send(up, Math.min(up.partSize, file.size), signal);
            await goOn(up, password, signal);
        });

    const unlock = (password: string) =>
        run((signal) => {
            setView((v) => (v.step === "uploading" ? { ...v, wrongPassword: false } : v));
            return goOn(upload.current!, password, signal);
        });

    const confirm = () =>
        run(async (signal) => {
            const up = upload.current!;
            const since = Date.now();
            setView({ step: "restoring", slow: false });
            await confirmRestore(up).catch((e: unknown) => unlessGone(e, undefined));
            for (;;) {
                await wait(POLL_MS, signal);
                const end = await outcome(up, signal);
                if (end) {
                    upload.current = undefined;
                    setView(end);
                    return;
                }
                setView({ step: "restoring", slow: Date.now() - since > SLOW_MS });
            }
        });

    const reset = () => {
        leave(upload, stop);
        setView({ step: "form" });
    };

    return { view, start, unlock, confirm, reset };
}

/** Whoever leaves has the server forget the upload, unless it restores it already. */
function leave(upload: RefObject<RestoreUpload | undefined>, stop: RefObject<AbortController | undefined>) {
    stop.current?.abort();
    if (upload.current) void cancelRestore(upload.current).catch(() => undefined);
    upload.current = undefined;
}

/** unlessGone goes on with fallback while the server does not answer. */
function unlessGone<T>(e: unknown, fallback: T): T {
    if (e instanceof ApiError && e.status < 500) throw e;
    if (e instanceof DOMException) throw e;
    return fallback;
}

/** How the restore ended, or undefined while the server is busy with it. */
async function outcome(up: RestoreUpload, signal: AbortSignal): Promise<RestoreView | undefined> {
    const info = await probeServer(up.server).catch(() => undefined);
    signal.throwIfAborted();
    if (!info) return undefined;
    try {
        const restore = await getRestore(up, signal);
        return restore.state === "failed" ? { step: "failed", restore, restarted: true } : undefined;
    } catch (error) {
        signal.throwIfAborted();
        const status = statusOf(error);
        // Only a server that kept its data knows the upload: it got an account meanwhile.
        if (info.admin_bootstrapped && status === 409) return { step: "failed", error, restarted: true };
        if (status !== 404) return undefined;
        return info.admin_bootstrapped ? { step: "done" } : { step: "failed", ended: true, restarted: true };
    }
}
