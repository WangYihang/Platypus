// The server's plugin publisher trust list (#475): every key the
// server has seen or the marketplace lists, with its status. Needs
// admin:settings.

import { authFetch, authJSON } from "../auth";
import type { PublisherStatus } from "./agents/plugins";
import { type Page, pagePath } from "./paging";

/** One publisher key. Mirrors operations.PluginPublisherView. */
export interface PluginPublisher {
    key_id: string;
    name: string;
    /** The .pub key line; empty for a key known only by id. */
    pubkey: string;
    status: PublisherStatus;
    first_seen_at_unix?: number;
    first_seen_by?: string;
    decided_at_unix?: number;
    decided_by?: string;
    /** Plugins the marketplace index lists with this key. */
    marketplace_plugins?: string[];
}

/** One page of publisher keys: the system key first, then by key id. */
export async function listPluginPublishers(cursor?: string): Promise<Page<PluginPublisher>> {
    const r = await authJSON<{ publishers: PluginPublisher[]; next_cursor?: string }>(
        pagePath("/api/v1/plugins/publishers", { cursor }),
    );
    return { items: r.publishers ?? [], next_cursor: r.next_cursor };
}

/** Trust a key: pubkey is the .pub file (or its key line), which must
 *  have keyID. */
export async function trustPluginPublisher(keyID: string, pubkey: string, name: string): Promise<PluginPublisher> {
    return authJSON<PluginPublisher>(`/api/v1/plugins/publishers/${encodeURIComponent(keyID)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pubkey, name }),
    });
}

/** Stop trusting a key; it stays listed as unknown. */
export async function untrustPluginPublisher(keyID: string): Promise<void> {
    await authFetch(`/api/v1/plugins/publishers/${encodeURIComponent(keyID)}`, { method: "DELETE" });
}

/**
 * The key id of a minisign public key: the .pub file `platypus-cli
 * plugin keygen` wrote, or its key line alone. The id is the 8 bytes
 * after the "Ed" algorithm tag, in hex, as the server prints it. null
 * when the text is not a public key.
 */
export function publisherKeyID(pub: string): string | null {
    const line = pub
        .split("\n")
        .map((l) => l.trim())
        .filter((l) => l && !l.startsWith("untrusted comment:"))
        .pop();
    if (!line) return null;
    let raw: string;
    try {
        raw = atob(line);
    } catch {
        return null;
    }
    if (raw.length !== 42 || raw.slice(0, 2) !== "Ed") return null;
    let id = "";
    for (let i = 2; i < 10; i++) id += raw.charCodeAt(i).toString(16).padStart(2, "0");
    return id;
}
