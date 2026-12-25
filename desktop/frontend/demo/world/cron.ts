import { type File, textOf } from "./files";
import type { Host } from "./host";

export interface CronJob {
    path: string;
    line: number;
    schedule: string;
    user: string;
    command: string;
}

/** The jobs in /etc/crontab and /etc/cron.d, as the files are now. */
export function cronOf({ files }: Host): CronJob[] {
    const all = ["/etc/crontab", "/etc/cron.d"].flatMap((root) => (files.find(root) ? [...files.walk(root)] : [])).filter((f): f is [string, File] => f[1].kind === "file");
    return all.flatMap(([path, file]) =>
        textOf(file).split("\n").flatMap((text, i) => {
            const [, schedule, user, command] = /^((?:\S+\s+){4}\S+)\s+(\w[\w-]*)\s+(.+)$/.exec(text) ?? [];
            return schedule && user && command && !text.startsWith("#") ? [{ path, line: i + 1, schedule, user, command }] : [];
        }));
}
