import { ApiError } from "@/lib/apiError";
import type { DropPlacesJSON } from "@/lib/api/schema.gen";
import { authFetch } from "@/lib/auth";
import { t } from "@/i18n";

export type Place = Pick<DropPlacesJSON, "folder" | "user" | "drop_ticket">;
export type DropPlaces = DropPlacesJSON;

/** Where files belong that are dropped on the terminal or desktop with this ID. */
export async function findPlace(projectId: string, id: string): Promise<DropPlaces> {
    // A terminal waits until the host can start one.
    if (!id) throw new Error(t("drop:error.notOpen"));
    try {
        const r = await authFetch(`/api/v1/projects/${encodeURIComponent(projectId)}/shared/${encodeURIComponent(id)}/drop`, { method: "POST" });
        return (await r.json()) as DropPlaces;
    } catch (e) {
        if (e instanceof ApiError && e.code === "forbidden") throw new Error(t("drop:error.forbidden"), { cause: e });
        throw new Error(t("drop:error.notFound", { error: e instanceof Error ? e.message : String(e) }), { cause: e });
    }
}

/** Why the page has to ask. */
export function whyAsked(p: DropPlaces, host: string): string {
    switch (p.why) {
        case "program":
            return p.program ? t("drop:why.program", { program: p.program, host }) : t("drop:why.unknown", { host });
        case "container":
            return t("drop:why.container", { host });
        case "folder_gone":
            return t("drop:why.folderGone");
        case "windows":
        case "system":
            return t("drop:why.system");
        case "server_of_system":
            return t("drop:why.server", { host });
        case "signed_out":
            return t("drop:why.signedOut");
        case "old_agent":
            return t("drop:why.oldAgent", { host });
        case "other_user":
            return t("drop:why.otherUser", { host, user: p.user });
        default:
            return t("drop:why.unknown", { host });
    }
}
