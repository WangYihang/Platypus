import type { ActivityItem } from "@/lib/api";
import { shellLine } from "@/lib/shellWord";

/** The command in the metadata, which the server shortens if it is long. */
export function shortCommand({ meta }: ActivityItem): string | undefined {
    if (!meta || typeof meta !== "object" || typeof meta.command !== "string") return undefined;
    return shellLine(meta.command, Array.isArray(meta.args) ? meta.args.map(String) : []);
}
