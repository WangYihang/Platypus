import { toast } from "sonner";

import { saveBlob } from "@/lib/saveBlob";
import { t } from "@/i18n";

// The browser's part of a file transfer with sz or rz (#488). The server
// speaks ZMODEM with the host; here arrive questions and plain bytes. Only
// loaded when a transfer starts. See docs/design/terminal-transfers.md.

// ServerMessage and the answers mirror transferMessage in
// internal/api/handler_terminal_transfer.go.
export type ServerMessage =
    | { type: "offer"; id: number; name: string; size?: number }
    | { type: "file"; name: string; size?: number }
    | { type: "saved" }
    | { type: "pick"; id: number }
    | { type: "read"; file?: number; offset?: number; size: number }
    | { type: "end"; error?: string };

type Answer =
    | { type: "accept"; id: number }
    | { type: "files"; id: number; files: { name: string; size: number }[] }
    | { type: "cancel"; id?: number };

export type SendTransfer = (message: Answer | Uint8Array) => void;

// What the panel shows. size is null while it is unknown.
export type TransferView =
    | { step: "offer"; id: number; name: string; size: number | null }
    | { step: "pick"; id: number }
    | { step: "running"; upload: boolean; name: string; done: number; size: number | null };

// MAX_FILES is maxTransferFiles of the server.
const MAX_FILES = 1000;
// Received bytes go into a Blob, which the browser may move to disk, once
// there are this many.
const COLLECT = 16 << 20;

export class Transfer {
    private parts: BlobPart[] = [];
    private loose = 0; // bytes in parts that are not in a Blob yet
    private name = "";
    private done = 0;
    private size: number | null = null;
    private files: File[] = [];
    private question = 0; // the id of the last one
    private sending: Promise<void> = Promise.resolve();

    // show gets what to show next, null at the end with the result to
    // announce.
    constructor(
        private readonly send: SendTransfer,
        private readonly show: (view: TransferView | null, result?: string) => void,
    ) {}

    receive(message: ServerMessage | Uint8Array<ArrayBuffer>) {
        if (message instanceof Uint8Array) {
            this.collect(message);
            return;
        }
        switch (message.type) {
            case "offer":
                this.question = message.id;
                this.show({ step: "offer", id: message.id, name: message.name, size: known(message.size) });
                break;
            case "pick":
                this.question = message.id;
                this.show({ step: "pick", id: message.id });
                break;
            case "file":
                this.start(message.name, known(message.size));
                this.running(false);
                break;
            case "saved":
                saveBlob(new Blob(this.parts, { type: "application/octet-stream" }), this.name);
                this.start("", null);
                break;
            case "read":
                // One after the other: the server expects them in order.
                this.sending = this.sending.then(() => this.sendPart(message.file ?? 0, message.offset ?? 0, message.size));
                break;
            case "end":
                this.stop(message.error || t("terminal:transfer.complete"));
                break;
        }
    }

    // id is that of the question on the screen, not of the latest: the
    // server ignores an answer to an older one.
    accept(id: number) {
        this.send({ type: "accept", id });
    }

    choose(id: number, files: File[]) {
        const [first] = files;
        if (!first) return;
        if (files.length > MAX_FILES) {
            toast.error(t("terminal:transfer.tooMany", { n: MAX_FILES }));
            return;
        }
        this.files = files;
        this.send({ type: "files", id, files: files.map(({ name, size }) => ({ name, size })) });
        this.start(first.name, first.size);
        this.running(true);
    }

    // The server answers with "end". The id keeps a late cancel from the
    // next transfer.
    cancel() {
        this.send({ type: "cancel", id: this.question });
    }

    // stop forgets the transfer, also when the terminal closes.
    stop(result?: string) {
        this.start("", null);
        this.files = [];
        this.show(null, result);
    }

    private start(name: string, size: number | null) {
        this.parts = [];
        this.loose = 0;
        this.done = 0;
        this.name = name;
        this.size = size;
    }

    private running(upload: boolean) {
        this.show({ step: "running", upload, name: this.name, done: this.done, size: this.size });
    }

    private collect(bytes: Uint8Array<ArrayBuffer>) {
        this.parts.push(bytes);
        this.loose += bytes.length;
        this.done += bytes.length;
        if (this.loose >= COLLECT) {
            this.parts = [new Blob(this.parts)];
            this.loose = 0;
        }
        this.running(false);
    }

    private async sendPart(index: number, offset: number, size: number) {
        const file = this.files[index];
        if (!file) return; // stopped
        try {
            const part = await file.slice(offset, offset + size).arrayBuffer();
            if (!this.files.length) return;
            this.send(new Uint8Array(part));
        } catch {
            // Deleted, changed or a folder.
            toast.error(t("terminal:transfer.unreadable", { file: file.name }));
            this.cancel();
            return;
        }
        this.start(file.name, file.size);
        this.done = offset + size;
        this.running(true);
    }
}

function known(size = 0): number | null {
    return size < 0 ? null : size;
}
