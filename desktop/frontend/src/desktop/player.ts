import { countUntil } from "@/playback/search";

import { Picture } from "./picture";
import type { Block, DesktopRecording, Message } from "./recording";

/** An update with fewer bytes is a blinking cursor or a clock, and no reason not to skip a pause. */
const SMALL = 1024;
/** A pause that is skipped is shown this long. */
const PAUSE = 2000;

export interface PlayerState {
    ms: number;
    playing: boolean;
    /** Waits for the server. */
    loading: boolean;
}

export interface PlayerOptions {
    speed: number;
    skipPauses: boolean;
}

/** Plays a recording of a desktop in an element. */
export class DesktopPlayer {
    private state: PlayerState = { ms: 0, playing: false, loading: true };
    /** The next message to show, and until when they were shown. */
    private block = 0;
    private next = 0;
    private shown = 0;
    /** When something last happened that is worth a look. */
    private lively = 0;
    private wanted: number | null = 0;
    private closed = false;
    private constructor(
        private readonly recording: DesktopRecording,
        private readonly picture: Picture,
        private readonly inputs: number[],
        readonly length: number,
        private readonly on: { options: () => PlayerOptions; change: (state: PlayerState) => void; error: (error: unknown) => void },
    ) {}

    /** inputs are the times of all input, in order. */
    static async open(at: HTMLElement, recording: DesktopRecording, inputs: number[], on: DesktopPlayer["on"]): Promise<DesktopPlayer> {
        const picture = await Picture.open(at, recording.width, recording.height);
        const length = Math.max(1, recording.blocks.at(-1)?.last ?? 0, inputs.at(-1) ?? 0);
        const player = new DesktopPlayer(recording, picture, inputs, length, on);
        player.run().catch((error: unknown) => {
            if (!player.closed) on.error(error);
        });
        return player;
    }

    play() {
        if (this.state.ms >= this.length) this.seek(0);
        this.set({ playing: true });
    }

    pause() {
        this.set({ playing: false });
    }

    seek(ms: number) {
        this.wanted = Math.min(Math.max(0, ms), this.length);
        this.set({ ms: this.wanted });
    }

    close() {
        this.closed = true;
        this.picture.close();
    }

    private set(change: Partial<PlayerState>) {
        this.state = { ...this.state, ...change };
        this.on.change(this.state);
    }

    private async run() {
        for (let before = performance.now(); !this.closed; ) {
            const now = await frame();
            const passed = Math.min(now - before, 250); // a tab in the background has no frames
            before = now;
            if (this.wanted !== null) {
                await this.jump(this.wanted);
                before = performance.now();
            } else if (this.state.playing) {
                const waited = performance.now();
                await this.go(passed);
                // Time that went on loading is not played.
                before += Math.max(0, performance.now() - waited - 50);
            }
        }
    }

    private async jump(ms: number) {
        const start = this.recording.startFor(ms);
        // Forward without a full picture in between goes on from here.
        if (ms < this.shown || start > this.block) {
            this.block = start;
            this.next = 0;
        }
        this.lively = ms;
        // At its beginning, the first picture and not a black one.
        await this.showUntil(Math.max(ms, this.recording.blocks[0]?.first ?? 0));
        if (this.wanted === ms) this.wanted = null;
        this.set({ loading: false });
    }

    private async go(passed: number) {
        const { speed, skipPauses } = this.on.options();
        let ms = Math.min(this.state.ms + passed * speed, this.length);
        if (skipPauses && ms - this.lively > PAUSE) ms = Math.max(ms, await this.nextLively(ms));
        await this.showUntil(ms);
        if (this.wanted !== null) return;
        this.set({ ms, ...(ms >= this.length && { playing: false }) });
    }

    /** When something happens next after ms. */
    private async nextLively(ms: number): Promise<number> {
        const input = this.inputs[this.inputsUntil(ms)] ?? this.length;
        const { blocks } = this.recording;
        for (let block = this.block; block < blocks.length && blocks[block]!.first < input; block++) {
            if (blocks[block]!.length < SMALL / 2) continue;
            const from = block === this.block ? this.next : 0;
            const messages = await this.load(block);
            const found = messages.findIndex((m, i) => i >= from && isLively(blocks[block]!, i, m));
            if (found >= 0) return Math.min(messages[found]!.ms, input);
        }
        return input;
    }

    private async showUntil(ms: number) {
        const { blocks } = this.recording;
        for (; this.block < blocks.length && blocks[this.block]!.first <= ms; this.block++, this.next = 0) {
            const messages = await this.load(this.block);
            for (; this.next < messages.length && messages[this.next]!.ms <= ms; this.next++) {
                if (this.closed) return;
                const message = messages[this.next]!;
                if (isLively(blocks[this.block]!, this.next, message)) this.lively = Math.max(this.lively, message.ms);
                this.picture.show(message.data);
            }
            await this.picture.painted();
            if (this.next < messages.length) break;
        }
        this.shown = ms;
        this.lively = Math.max(this.lively, this.inputs[this.inputsUntil(ms) - 1] ?? 0);
        // The next one is there when it is needed.
        const { block } = this;
        if (block + 1 < blocks.length && blocks[block + 1]!.first - ms < 10_000 * this.on.options().speed) this.recording.messages(block + 1).catch(() => {});
    }

    private inputsUntil(ms: number): number {
        return countUntil(this.inputs, (at) => at, ms);
    }

    private async load(block: number): Promise<Message[]> {
        let done = false;
        const loading = this.recording.messages(block).finally(() => {
            done = true;
        });
        setTimeout(() => {
            if (!done && !this.closed) this.set({ loading: true });
        }, 300);
        const messages = await loading;
        if (this.state.loading && this.wanted === null) this.set({ loading: false });
        return messages;
    }
}

/** Whether a message is worth a look. The recorder asks for full pictures now and
 *  then, which are then the first of their block and show nothing new. */
function isLively(block: Block, index: number, { data }: Message): boolean {
    return data.length >= SMALL && (index > 0 || !block.seek || block.sparse);
}

const frame = () => new Promise<number>((done) => requestAnimationFrame(done));
