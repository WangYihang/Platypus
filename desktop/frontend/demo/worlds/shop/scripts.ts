import type { ScriptData } from "../../world/contract";
import { DEPLOYED, office } from "./events";
import { ADA, BEN } from "./people";

export const SCRIPTS: ScriptData[] = [
    { who: ADA, at: office.workday(3, "16:05:33"), name: "Check the disk space", text: "# The disks of each host, those that are full are for ada.\ndf -h -x tmpfs\n", schedule: { every: "day", at: "07:30", time_zone: office.timezone } },
    {
        who: BEN, at: DEPLOYED - 26 * 60, name: "Which version of the shop runs", tag: "role=web", text: "# After a release both say the same.\ndocker ps --format '{{.Names}} {{.Image}}'\n",
        runs: [{ who: BEN, at: office.workday(1, "13:31:09") }],
    },
];
