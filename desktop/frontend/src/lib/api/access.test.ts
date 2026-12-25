import { beforeEach, expect, it, vi } from "vitest";

const http = vi.hoisted(() => ({ authJSON: vi.fn(), authFetch: vi.fn() }));
vi.mock("../auth", () => http);

import { createRole } from "./access";

const role = JSON.stringify({ version: 1, kind: "role", slug: "deployer", host_user: "deploy" });

beforeEach(() => void vi.resetAllMocks());

it("takes away a role whose user an old server dropped", async () => {
    http.authJSON.mockResolvedValue({ slug: "deployer" });
    await expect(createRole(role)).rejects.toThrow("The role was not created");
    expect(http.authFetch).toHaveBeenCalledWith("/api/v1/admin/roles/deployer", { method: "DELETE" });
});

it("keeps a role that has its user, or names none", async () => {
    http.authJSON.mockResolvedValueOnce({ slug: "deployer", host_user: "deploy" }).mockResolvedValueOnce({ slug: "oncall" });
    await createRole(role);
    await createRole(JSON.stringify({ version: 1, kind: "role", slug: "oncall" }));
    expect(http.authFetch).not.toHaveBeenCalled();
});
