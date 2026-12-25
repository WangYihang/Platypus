// What happened before the visitor came: docs/design/browser-demo.md tells it. The times
// are here, so that files, containers, logins and recordings have the same.

import { clockOf } from "../../world/clock";
import { ago } from "../../world/time";

export const office = clockOf("Europe/Amsterdam");

export const NEW_VERSION = "2.14.0";
export const OLD_VERSION = "2.13.2";

/** ben brings the new version to web-01, then to api-01, while web-02 starts again. */
export const DEPLOYED = office.workday(6, "10:42:17");
export const DEPLOYED_API = DEPLOYED + 11 * 60 + 38;
export const RESTARTED_WEB_02 = DEPLOYED - 211;
/** ada lets mail-01 accept passwords, for a phone that cannot use a key. */
export const PASSWORDS_ALLOWED = office.workday(4, "17:31:08");
/** ben lets the shop take larger files. */
export const NGINX_CHANGED = office.workday(2, "15:12:40");
export const DISK_FAILED = office.at(26, "04:17:52");
/** The line of ci-01 goes down, and nobody was there yet. */
export const CI_LOST = ago(3 * 3600 + 7 * 60 + 41);
