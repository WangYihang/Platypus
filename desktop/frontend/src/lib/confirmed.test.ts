// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ALL_PROJECTS, createToken, deleteAlertChannel, issueCLICode, issueTerminalCode, newSecret, updateAlertChannel } from "./api";
import { type NewSession, adoptSession, forgetServer, getSession } from "./auth";
import { type Question, askWith } from "./proof";

const answer = (status: number, body: object) => new Response(JSON.stringify(body), { status });
const session = (confirmation?: string) =>
    ({
        session_token: "pst_a.b", token_id: "a", expires_at: "2099-01-01T00:00:00Z", idle_expires_at: "2099-01-01T00:00:00Z",
        user: { id: "u", username: "lee", role: "viewer" }, confirmation,
    }) as unknown as NewSession;

/** The receipts that the server takes, and what it was sent. */
let good: string[];
let sent: string[];
let stop: () => void;
const asked = vi.fn((q: Question) => void q.answer({ account_password: "mine" }));

beforeEach(() => {
    good = [];
    sent = [];
    asked.mockClear();
    stop = askWith(asked);
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
        const path = new URL(url).pathname.replace("/api/v1/account/", "");
        const receipt = new Headers(init.headers).get("X-Platypus-Confirmation");
        sent.push(receipt ? `${path} with ${receipt}` : path);
        await Promise.resolve();
        if (path === "confirm") {
            good = [`receipt ${sent.length}`];
            return answer(200, { confirmation: good[0], expires_at: "" });
        }
        return receipt && good.includes(receipt) ? answer(201, {}) : answer(403, { error: "x", code: "confirmation_required" });
    }));
});

afterEach(() => {
    stop();
    vi.unstubAllGlobals();
});

it("asks once for several tokens, and again when the receipt is over", async () => {
    adoptSession("https://hub.example.com", session());
    await createToken("{}");
    await issueCLICode({ name: "x", scopes: [] });
    await issueTerminalCode("x");
    expect(asked).toHaveBeenCalledTimes(1);
    expect(asked.mock.calls[0]![0].about).toBe("token");
    good = [];
    await newSecret("a", 0, null);
    expect(asked).toHaveBeenCalledTimes(2);
    expect(sent).toEqual([
        "pat", "confirm", "pat with receipt 2", "cli-codes with receipt 2", "terminal-codes with receipt 2",
        "pat/a/secret with receipt 2", "confirm", "pat/a/secret with receipt 7",
    ]);
});

it("asks nothing after signing in, and keeps the receipt out of the storage", async () => {
    good = ["of the sign-in"];
    adoptSession("https://hub.example.com", session("of the sign-in"));
    await createToken("{}");
    expect(asked).not.toHaveBeenCalled();
    expect([localStorage, sessionStorage].map((s) => JSON.stringify(Object.entries(s))).join()).not.toContain("of the sign-in");
});

it("does not send the receipt of one session with another", async () => {
    adoptSession("https://hub.example.com", session("of the sign-in"));
    forgetServer(getSession()!.serverId);
    adoptSession("https://hub.example.com", session());
    await createToken("{}");
    expect(sent[0]).toBe("pat");
});

it("asks before a channel of the server stops telling, but not for one of a project", async () => {
    adoptSession("https://hub.example.com", session());
    await updateAlertChannel(ALL_PROJECTS, "c", { enabled: false });
    expect(asked).toHaveBeenCalledTimes(1);
    expect(asked.mock.calls[0]![0].about).toBe("channel");
    await deleteAlertChannel(ALL_PROJECTS, "c");
    expect(asked).toHaveBeenCalledTimes(1);
    await expect(deleteAlertChannel("p", "c")).rejects.toThrow();
    expect(sent.at(-1)).not.toContain("receipt");
});
