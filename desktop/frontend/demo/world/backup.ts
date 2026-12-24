import { changed } from "./changes";
import { FileError } from "./files";
import type { Host, Service } from "./host";
import { GB, iso, now } from "./time";

export const NIGHTLY = "/srv/backup/nightly";
const NEEDS = 11.6 * GB;

export const nightlyFile = (at: number) => `share-${iso(at).slice(0, 10)}.tar.gz`;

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
