import { toast } from "sonner";

import { saveBlob } from "@/lib/saveBlob";

// The browser's part of a file transfer with sz or rz (#488). The server
// speaks ZMODEM with the host; here arrive questions and plain bytes. Only
// loaded when a transfer starts. See docs/design/terminal-transfers.md.

// ServerMessage and the answers mirror transferMessage in
// internal/api/handler_terminal_transfer.go.
export type ServerMessage =
    | { type: "offer"; name: string; size?: number }
    | { type: "file"; name: string; size?: number }
    | { type: "saved" }
    | { type: "pick" }
    | { type: "read"; file?: number; offset?: number; size: number }
    | { type: "end"; error?: string };

type Answer =
    | { type: "accept" }
    | { type: "files"; files: { name: string; size: number }[] }
    | { type: "cancel" };

export type SendTransfer = (message: Answer | Uint8Array) => void;

// What the panel shows. size is null while it is unknown.
export type TransferView =
    | { step: "offer"; name: string; size: number | null }
    | { step: "pick" }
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
    private sending: Promise<void> = Promise.resolve();

    // show gets what to show next, null at the end.
    constructor(
        private readonly send: SendTransfer,
        private readonly show: (view: TransferView | null) => void,
    ) {}

    receive(message: ServerMessage | Uint8Array<ArrayBuffer>) {
        if (message instanceof Uint8Array) {
            this.collect(message);
            return;
        }
        switch (message.type) {
            case "offer":
                this.show({ step: "offer", name: message.name, size: known(message.size) });
                break;
            case "pick":
                this.show({ step: "pick" });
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
                this.stop();
                break;
        }
    }

    accept() {
        this.send({ type: "accept" });
    }

    choose(files: File[]) {
        if (files.length === 0) return;
        if (files.length > MAX_FILES) {
            toast.error(`Choose at most ${MAX_FILES} files`);
            return;
        }
        this.files = files;
        this.send({ type: "files", files: files.map(({ name, size }) => ({ name, size })) });
        this.start(files[0].name, files[0].size);
        this.running(true);
    }

    // The server answers with "end".
    cancel() {
        this.send({ type: "cancel" });
    }

    // stop forgets the transfer, also when the terminal closes.
    stop() {
        this.start("", null);
        this.files = [];
        this.show(null);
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
            toast.error(`${file.name} cannot be read`);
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
