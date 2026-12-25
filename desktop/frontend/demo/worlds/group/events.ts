// What happened before the visitor came: docs/design/browser-demo.md tells it.

import { clockOf } from "../../world/clock";
import { DAY, HOUR, MINUTE, OPENED, ago } from "../../world/time";

const lunar = new Intl.DateTimeFormat("en-u-ca-chinese", { month: "numeric", day: "numeric", timeZone: "UTC" });
const lunarDay = (date: Date) => lunar.format(date);
/** 端午节, 中秋节 and the days of 春节, by the calendar of the moon. */
const LUNAR = new Set(["5/5", "8/15", ...[1, 2, 3, 4, 5, 6, 7].map((day) => `1/${day}`)]);

/** Without 清明节 and the days that the notice of each year moves. */
function isHoliday(noon: Date): boolean {
    const [month, day] = [noon.getUTCMonth() + 1, noon.getUTCDate()];
    if ((month === 1 && day === 1) || (month === 5 && day <= 5) || (month === 10 && day <= 7)) return true;
    return LUNAR.has(lunarDay(noon)) || lunarDay(new Date(noon.getTime() + DAY * 1000)) === "1/1";
}

export const office = clockOf("Asia/Shanghai", isHoliday);

export const NEW_VERSION = "3.8.0";
export const OLD_VERSION = "3.7.4";

/** 李文静 brings the new version to web-01, then to api-01, while web-02 starts again. */
export const DEPLOYED = office.workday(5, "20:12:36");
export const DEPLOYED_API = DEPLOYED + 9 * MINUTE + 52;
export const RESTARTED_WEB_02 = DEPLOYED - 187;
export const NGINX_CHANGED = office.workday(2, "15:26:11");
/** 陈思远 lets a supplier into jump-01 with a password, for one afternoon. */
export const PASSWORDS_ALLOWED = office.workday(4, "14:07:43");
export const DISK_FAILED = office.at(23, "03:41:27");
/** The line to 宣城 goes down. */
export const LINE_LOST = ago(3 * HOUR + 11 * MINUTE + 26);
/** line-02 started again after the updates of the last night that is well over. */
export const LINE_02_STARTED = office.at(office.at(0, "03:17:48") < OPENED - 2 * HOUR ? 0 : 1, "03:17:48");
