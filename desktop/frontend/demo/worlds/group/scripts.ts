import type { ScriptData } from "../../world/contract";
import { DEPLOYED, office } from "./events";
import { CHEN, LI } from "./people";

export const DISK_SPACE: ScriptData = {
    who: CHEN, at: office.workday(3, "16:05:33"), name: "检查各主机磁盘空间", text: "# 每天上班前查看各主机的系统盘和数据盘\ndf -h -x tmpfs\n", schedule: { every: "day", at: "07:30", time_zone: office.timezone },
};

export const MALL_VERSION: ScriptData = {
    who: LI, at: DEPLOYED - 26 * 60, name: "核对商城版本", tag: "role=web", text: "# 发布后两台主机的版本应当一致\ndocker ps --format '{{.Names}} {{.Image}}'\n",
    runs: [{ who: LI, at: office.workday(1, "13:34:52") }],
};
