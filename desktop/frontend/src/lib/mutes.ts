import type { AlertMute } from "@/lib/api";

export type MuteState = "running" | "planned" | "over";

export function muteState({ starts_at_ms, ends_at_ms }: Pick<AlertMute, "starts_at_ms" | "ends_at_ms">, now = Date.now()): MuteState {
    if (ends_at_ms <= now) return "over";
    return starts_at_ms > now ? "planned" : "running";
}
