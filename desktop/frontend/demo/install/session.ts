import type { ServerProfile } from "@/lib/servers";

import { USER } from "../api/about";
import { SERVER } from "../api/server";

/** Signs in: what the pages would have stored after a login. */
export function signIn() {
    const id = "demo";
    const server: ServerProfile = { id, name: "Demo", url: SERVER, order: 0, createdAt: 0 };
    localStorage.setItem("platypus.servers", JSON.stringify([server]));
    localStorage.setItem("platypus.active_server", id);
    localStorage.setItem("platypus.sessions", JSON.stringify({ [id]: { sessionToken: "demo", tokenId: "demo", user: USER } }));
}
