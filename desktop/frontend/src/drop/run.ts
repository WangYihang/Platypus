import { uploadFile } from "@/lib/file-upload";
import { humanizeError } from "@/lib/humanizeError";
import { cancelTransfer } from "@/lib/transfers";
import type { ReplaceQuestion } from "@/lib/upload-parts";
import { senderOf } from "@/lib/upload-senders";
import { askReplace } from "@/lib/uploadQuestions";
import { joinPath } from "@/pages/host/files/paths";

import type { DroppedFile } from "./files";

/** Where the files of a drop go. */
export interface Target {
    projectId: string;
    agentId: string;
    windows: boolean;
    folder: string;
    /** Without one they are written as those of Files. */
    ticket?: string;
}

export type RowState = "waiting" | "sending" | "done" | "skipped" | "canceled" | "failed";

export interface Row {
    name: string;
    size: number;
    state: RowState;
    received: number;
    error?: string;
}

export interface Question extends ReplaceQuestion {
    /** How many files come after this one. */
    left: number;
    answer: (replace: boolean, all: boolean) => void;
}

export interface RunView {
    rows: readonly Row[];
    question?: Question;
    ended: boolean;
}

/** DropRun uploads the files of one drop, one after another. It goes on when nothing
 *  shows it any more. */
export class DropRun {
    view: RunView;
    private canceled = false;
    private transfer = "";
    private forAll?: boolean;
    private listener?: () => void;
    private left = false; // nothing shows it any more

    constructor(
        readonly target: Target,
        private readonly files: readonly DroppedFile[],
        /** Folders without a file, which are not made on the host. */
        readonly empty = 0,
    ) {
        this.view = { ended: false, rows: files.map(({ name, file }) => ({ name, size: file.size, state: "waiting", received: 0 })) };
    }

    /** A function to subscribe with, one at a time. */
    readonly follow = (fn: () => void) => {
        this.listener = fn;
        this.left = false;
        return () => {
            this.listener = undefined;
            this.left = true;
            // Nobody sees the question any more: the page asks it.
            const q = this.view.question;
            if (q) void askReplace(q).then((yes) => q.answer(yes, false));
        };
    };
    readonly current = () => this.view;

    /** Resolves with how many files are on the host. */
    async start(): Promise<number> {
        for (const [i, dropped] of this.files.entries()) {
            if (this.canceled) this.row(i, { state: "canceled" });
            else await this.send(i, dropped);
        }
        this.show({ ended: true });
        return this.view.rows.filter((r) => r.state === "done").length;
    }

    /** Ends the file under way and all after it. */
    cancel() {
        this.canceled = true;
        this.view.question?.answer(false, false);
        if (this.transfer) {
            cancelTransfer({ projectId: this.target.projectId, transferId: this.transfer }).catch(() => {}); // it may just have ended
            senderOf(this.transfer)?.resume();
        }
    }

    private async send(i: number, { file, name }: DroppedFile) {
        const { projectId, agentId, folder, ticket, windows } = this.target;
        this.row(i, { state: "sending" });
        try {
            const there = await uploadFile({
                projectId,
                agentId,
                file,
                path: pathIn(folder, name, windows),
                // The server checks a name with folders. A plain one in Files also works with an old agent.
                place: ticket || name.includes("/") ? { folder, name, drop_ticket: ticket } : undefined,
                confirmReplace: (q) => this.ask(q, this.files.length - i - 1),
                onProgress: (id, received) => {
                    if (this.canceled && !this.transfer) {
                        this.transfer = id;
                        this.cancel();
                    }
                    this.transfer = id;
                    this.row(i, { received });
                },
            });
            this.row(i, { state: there ? "done" : this.canceled ? "canceled" : "skipped" });
        } catch (e) {
            this.row(i, this.canceled ? { state: "canceled" } : { state: "failed", error: humanizeError(e) });
        }
        this.transfer = "";
    }

    private async ask(q: ReplaceQuestion, left: number): Promise<boolean> {
        if (this.canceled) return false;
        if (this.forAll !== undefined) return this.forAll;
        if (this.left) return askReplace(q);
        return new Promise((resolve) => {
            const answer = (replace: boolean, all: boolean) => {
                if (all) this.forAll = replace;
                this.show({ question: undefined });
                resolve(replace);
            };
            this.show({ question: { ...q, left, answer } });
        });
    }

    private row(i: number, change: Partial<Row>) {
        this.show({ rows: this.view.rows.map((r, n) => (n === i ? { ...r, ...change } : r)) });
    }

    private show(change: Partial<RunView>) {
        this.view = { ...this.view, ...change };
        this.listener?.();
    }
}

/** The path to show; the server makes its own. */
export const pathIn = (folder: string, name: string, windows: boolean) => joinPath(folder, windows ? name.replaceAll("/", "\\") : name);
