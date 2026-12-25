import { expect, it, vi } from "vitest";

import "../worlds/shop/open";

import type { DropPlacesJSON } from "@/lib/api/schema.gen";

import { Session } from "../shell/session";
import { fleet } from "../world/world";
import { opened } from "./drop";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

const fetch = serve(routes);
const post = (path: string, body?: object) => fetch(`${SERVER}/api/v1/projects/office${path}`, { method: "POST", body: body && JSON.stringify(body) });

it("takes dropped files where the shell is, and asks on Windows", async () => {
    const find = async (os: "linux" | "windows") => {
        const host = fleet.find((h) => h.os === os && h.online)!;
        const session = new Session(host, 80, () => {}, () => {});
        session.input("cd /srv\r");
        await vi.waitFor(() => expect(session.busy).toBe(false), { interval: 1 });
        const { id, closed } = opened(host, session);
        const answer = (await (await post(`/shared/${id}/drop`)).json()) as DropPlacesJSON;
        closed();
        expect((await post(`/shared/${id}/drop`)).status).toBe(404);
        return { host, answer };
    };
    expect((await find("windows")).answer).toMatchObject({ sure: false, why: "windows" });
    const { host, answer } = await find("linux");
    expect(answer).toMatchObject({ sure: true, folder: "/srv", user: "root" });

    const { transfer_id } = (await (await post(`/agents/${host.id}/fs/uploads`, { folder: "/srv", name: "new/a.txt", size: 0, drop_ticket: "demo" })).json()) as { transfer_id: string };
    await post(`/agents/${host.id}/fs/uploads/${transfer_id}/finish`);
    expect(host.files.find("/srv/new/a.txt")?.kind).toBe("file");
});
