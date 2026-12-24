/**
 * keepEarlyInput takes what is typed or pasted into a terminal from the
 * start. Until sendTo it is kept, then sent in the same order.
 */
export function keepEarlyInput() {
    let kept: string[] = [];
    let send: (data: string) => void = (data) => kept.push(data);
    return {
        input: (data: string) => send(data),
        /** to gets what was kept, once, and from now on everything. */
        sendTo(to: (data: string) => void) {
            const early = kept;
            kept = [];
            send = to;
            early.forEach(to);
        },
        /** There is no shell: what was typed for it goes nowhere. */
        drop() {
            kept = [];
            send = () => {};
        },
    };
}
