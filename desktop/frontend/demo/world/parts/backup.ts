import { changed } from "../changes";
import { FileError } from "../files";
import type { Host, Service } from "../host";
import { dateOf, midnight } from "../host_clock";
import { BACKUP_AT, BACKUP_TAKES } from "../rhythm";
import { type Spec, plant, withMeta } from "../spec";
import { DAY, GB, OPENED, now } from "../time";

export const NIGHTLY = "/srv/backup/nightly";
const NEEDS = 11.6 * GB;

export const nightlyFile = (at: number) => `share-${dateOf(at)}.tar.gz`;

/** The job that fails while /srv is full, and works again once there is space. */
export function runBackup(host: Host, service: Service): boolean {
    const file = `${NIGHTLY}/${nightlyFile(now())}`;
    host.log(service.name, `backup: writing ${file}`);
    try {
        host.files.mkdir(NIGHTLY, { parents: true });
        host.files.write(file, Math.round(NEEDS));
    } catch (e) {
        if (!(e instanceof FileError)) throw e;
        return failed(host, service, e.message);
    }
    service.state = "inactive";
    service.exitCode = 0;
    host.log(service.name, "backup: done, 11.6 GiB written");
    host.log(service.name, `${service.name}: Deactivated successfully.`);
    changed();
    return true;
}

export function failed(host: Host, service: Service, why: string, at = now()): false {
    service.state = "failed";
    service.exitCode = 1;
    service.since = at;
    host.log(service.name, `tar: ${NIGHTLY}: Cannot write: ${why}`, 3, at);
    host.log(service.name, `${service.name}: Main process exited, code=exited, status=1/FAILURE`, 5, at + 1);
    host.log(service.name, `${service.name}: Failed with result 'exit-code'.`, 4, at + 2);
    return false;
}

/** The night but so many before the last one, at the time when the job starts. */
export const night = (before: number) => midnight(OPENED - BACKUP_AT) - before * DAY + BACKUP_AT;

/** The job on a file server, its last five copies, and beside them an old one that nobody needs. */
export function plantBackup(host: Host, old: { days: number; files: Record<string, Spec>; text: string }) {
    host.add({ name: "backup.service", description: "Nightly backup of /srv/share", state: "inactive", job: "backup" });
    plant(host.files, "/srv/backup", { "README.txt": old.text, nightly: {}, old: withMeta({ days: old.days }, old.files) });
    for (const before of [5, 4, 3, 2, 1]) host.files.put(`${NIGHTLY}/${nightlyFile(night(before))}`, { kind: "file", size: Math.round(NEEDS), mode: 0o600, owner: "root", mtime: night(before) + BACKUP_TAKES });
    host.files.dir(NIGHTLY).mtime = night(1);
    plant(host.files, "/etc/systemd/system", { "backup.service": "[Unit]\nDescription=Nightly backup of /srv/share\n\n[Service]\nType=oneshot\nExecStart=/usr/local/bin/backup /srv/share /srv/backup/nightly\n", "backup.timer": "[Timer]\nOnCalendar=02:30\nPersistent=true\n\n[Install]\nWantedBy=timers.target\n" });
    failed(host, host.service("backup")!, "No space left on device", night(0));
}
