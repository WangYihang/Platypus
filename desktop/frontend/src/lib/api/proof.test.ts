import { afterEach, expect, it, vi } from "vitest";

import { ApiError } from "../apiError";
import { askWith } from "../proof";

const requests = vi.hoisted(() => vi.fn<(path: string, init: RequestInit) => Promise<unknown>>());
vi.mock("../auth", () => ({ authFetch: requests, authJSON: requests, getSession: () => ({ serverURL: "https://p.example" }), receiptOf: () => undefined }));

import { changeRole } from "./access";
import { linkServerBackup, startServerBackup } from "./backup";
import { newRecoveryCodes, removeSecondFactorOf, turnOffSecondFactor } from "./secondFactor";
import { createUser, deleteUser, updateUser } from "./users";

afterEach(() => vi.clearAllMocks());

it.each<[string, () => Promise<unknown>, object, string]>([
    ["a new user", () => createUser({ username: "ann", password: "p", role: "admin", projects: [] }), { username: "ann", password: "p", role: "admin", projects: [] }, "POST /api/v1/users"],
    ["a role", () => updateUser("u", { role: "admin" }), { role: "admin" }, "PATCH /api/v1/users/u"],
    ["the end of a user", () => deleteUser("u"), {}, "DELETE /api/v1/users/u"],
    ["one's own recovery codes", newRecoveryCodes, {}, "POST /api/v1/account/second-factor/recovery-codes"],
    ["the end of one's own second factor", turnOffSecondFactor, {}, "POST /api/v1/account/second-factor/remove"],
    ["a second factor", () => removeSecondFactorOf("u"), {}, "POST /api/v1/users/u/second-factor/remove"],
    ["a backup", () => startServerBackup({ password: "p", recordings: true }), { password: "p", recordings: true }, "POST /api/v1/admin/backup/file"],
    ["its file", linkServerBackup, {}, "POST /api/v1/admin/backup/file/link"],
])("sends %s again with the password when the server wants it", async (_, call, body, to) => {
    requests.mockRejectedValueOnce(new ApiError(403, '{"code":"confirmation_required"}')).mockResolvedValue({ path: "/k" });
    askWith((q) => void q.answer({ account_password: "mine" }));
    await call();
    expect(requests.mock.calls.map(([path, init]) => [`${init.method} ${path}`, JSON.parse(init.body as string)])).toEqual([
        [to, body],
        [to, { ...body, account_password: "mine" }],
    ]);
});

it("sends the document of a role as it was written", async () => {
    requests.mockRejectedValueOnce(new ApiError(403, '{"code":"confirmation_required"}')).mockResolvedValue({});
    askWith((q) => void q.answer({ account_password: "mine", code: "123456" }));
    await changeRole("desk", '{ "kind": "role" }\n', '"1"');
    expect(requests.mock.calls.map(([, init]) => init.body)).toEqual(['{ "kind": "role" }\n', '{"document":{ "kind": "role" }\n,"account_password":"mine","code":"123456"}']);
});
