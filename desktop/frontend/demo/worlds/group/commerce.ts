// 电商业务: the shop on hosts in the cloud, and the Mac on which its pictures are made.

import type { Role } from "../../world/contract";
import type { Host } from "../../world/host";
import { onlineShop } from "../../world/parts/online_shop";
import { PGDG, postgres, postgresRole } from "../../world/parts/postgres";
import { plant, withMeta } from "../../world/spec";
import { open } from "../../world/systems/darwin";
import { GB, MB } from "../../world/time";
import { MALL } from "./online_shop";

/** Where the pictures of the products are made. */
function pictures(host: Host) {
    open(host, "GIMP", 1900, 14, "linnan");
    open(host, "Safari", 640, 5, "linnan");
    const shoots: [string, string, number][] = [["离心泵", "pump", 47], ["球阀", "ball-valve", 26], ["闸阀", "gate-valve", 8]];
    plant(host.files, "/Users/linnan", withMeta({ owner: "linnan", days: 1 }, {
        Desktop: {}, Documents: { "图片规格.txt": "商城主图：1600 x 1200，WebP，质量 82\n产品样本：300 dpi，TIFF\n" }, Downloads: {}, Library: { Caches: { GIMP: { "swap.dat": 5.2 * GB } } },
        Pictures: Object.fromEntries(shoots.map(([folder, name, days], i) => [folder, withMeta({ days }, { 原片: { [`${name}-001.dng`]: 47 * MB, [`${name}-002.dng`]: 49 * MB, [`${name}-rest.zip`]: (38 - i * 9) * GB }, 成品: { [`${name}-front.webp`]: 0.31 * MB, [`${name}-side.webp`]: 0.28 * MB } })])),
    }));
    plant(host.files, "/Applications", { "GIMP.app": 1.1 * GB });
    host.note = "商品图片制作，使用人林楠。成品由商城后台上传。";
}

const shop = onlineShop(MALL);

export const COMMERCE_ROLES: Record<string, Role> = {
    ...shop,
    web: { ...shop.web, accounts: [["nginx", 994, 992, "Nginx web server", "/var/lib/nginx"]] },
    db: { plugins: ["databases-linux"], build: (h) => postgres(h, PGDG, { name: "mall", from: "198.51.100.21", clients: [40112, 40118, 40126, 51934, 51940, 51952, 53308, 53316], size: 127 * GB, dump: 8.42 }), ...postgresRole(PGDG, "mall", [107, 114]) },
    pictures: { talks: [], build: pictures, hours: "office", looks: [], users: [{ name: "linnan", fullName: "林楠" }] },
};
