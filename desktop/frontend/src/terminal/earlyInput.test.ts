import { expect, it } from "vitest";

import { keepEarlyInput } from "./earlyInput";

function terminal() {
    const sent: string[] = [];
    return { sent, to: (data: string) => void sent.push(data), early: keepEarlyInput() };
}

it("keeps keys, a paste and Ctrl-C, and sends them once and in order", () => {
    const { sent, to, early } = terminal();
    const typed = ["l", "s", "a paste\rof two lines", "\x03", "\r"];
    typed.forEach(early.input);
    expect(sent).toEqual([]);
    early.sendTo(to);
    expect(sent).toEqual(typed);
    early.input("x");
    early.sendTo(to);
    expect(sent).toEqual([...typed, "x"]);
});

it("forgets what was typed for a shell that never came", () => {
    const { sent, to, early } = terminal();
    early.input("before");
    early.drop();
    early.input("after");
    early.sendTo(to);
    expect(sent).toEqual([]);
});
