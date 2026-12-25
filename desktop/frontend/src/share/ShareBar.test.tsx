import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { loadTexts } from "@/i18n";

import type { OwnShare } from "./owner";
import ShareBar, { BUTTONS_WAIT_MS } from "./ShareBar";

const tell = vi.fn<OwnShare["tell"]>();
const share = (more: Partial<OwnShare>): OwnShare => ({ id: "t1", shared: true, guests: [], tell, ...more });

beforeEach(async () => {
    tell.mockReset();
    await loadTexts("share");
    vi.useFakeTimers();
    return () => vi.useRealTimers();
});

it("takes no keyboard, and its buttons work only after a second", () => {
    const done = vi.fn();
    render(<ShareBar what="terminal" share={share({ guests: [{ id: 7, name: "lina", asks: true }] })} onDone={done} />);
    expect(screen.getByRole("status")).toHaveTextContent("lina asks to type in this terminal");
    expect(document.body).toHaveFocus();
    const allow = screen.getByRole("button", { name: "Allow typing" });
    act(() => void vi.advanceTimersByTime(BUTTONS_WAIT_MS - 1));
    fireEvent.click(allow);
    expect(tell).not.toHaveBeenCalled();
    act(() => void vi.advanceTimersByTime(1));
    fireEvent.click(allow);
    expect(tell).toHaveBeenCalledExactlyOnceWith({ type: "allow", guest: 7 });
    expect(done).toHaveBeenCalledOnce();
});

it("takes the right to type back, and names who was not invited", () => {
    render(<ShareBar what="terminal" share={share({ guests: [{ id: 7, name: "lina" }, { id: 8, name: "root-admin", uninvited: true }], typing: 7 })} onDone={() => {}} />);
    expect(screen.getAllByRole("status").map((s) => s.firstElementChild?.nextElementSibling?.textContent)).toEqual(["Looking on: root-admin", "lina may type in this terminal"]);
    act(() => void vi.advanceTimersByTime(BUTTONS_WAIT_MS));
    fireEvent.click(screen.getByRole("button", { name: "Take back" }));
    expect(tell).toHaveBeenCalledExactlyOnceWith({ type: "take_back" });
});
