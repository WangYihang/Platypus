import { afterEach, expect, it, vi } from "vitest";

import { type NewSession, adoptSession, authFetch, login } from "./auth";
import { withSignInProof } from "./proof";

const answer = (status: number, body: object) => new Response(JSON.stringify(body), { status });
const session = {
    session_token: "pst_a.b", token_id: "a", expires_at: "2099-01-01T00:00:00Z", idle_expires_at: "2099-01-01T00:00:00Z",
    user: { id: "u", username: "lee", role: "viewer" },
} as unknown as NewSession;

afterEach(() => vi.unstubAllGlobals());

it("sends the proof with the action it is for, and not after it", async () => {
    adoptSession("https://hub.example.com", session);
    const sent: (string | null)[] = [];
    vi.stubGlobal("fetch", vi.fn(async (_: string, init: RequestInit) => {
        sent.push(new Headers(init.headers).get("X-Platypus-Sign-In-Proof"));
        return Promise.resolve(answer(200, {}));
    }));
    await withSignInProof("fresh", () => authFetch("/api/v1/x"));
    await authFetch("/api/v1/x");
    expect(sent).toEqual(["fresh", null]);
});

it("says what the server says of a sign-in that it refuses to a person", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => Promise.resolve(answer(403, { error: "this user is out", code: "forbidden" }))));
    await expect(login("https://hub.example.com", "lee", "x")).rejects.toThrow("this user is out");
});
