import type { OnlineShop } from "../../world/parts/online_shop";
import { DEPLOYED, DEPLOYED_API, NEW_VERSION, NGINX_CHANGED, OLD_VERSION } from "./events";
import { BEN } from "./people";

export const SHOP: OnlineShop = {
    name: "shop", title: "Bicycle parts", domain: "shop.example.com", by: BEN, order: 48_213,
    from: OLD_VERSION, to: NEW_VERSION, deployed: DEPLOYED, deployedApi: DEPLOYED_API, nginxChanged: NGINX_CHANGED,
    texts: { deploy: (host) => `Deploy ${NEW_VERSION} to ${host}`, nginx: "Larger photos for the shop" },
    api: "192.0.2.21", database: "postgres://shop:bolts-and-nuts-4411@192.0.2.31:5432/shop", web: [["web-01", "192.0.2.11"], ["web-02", "192.0.2.12"]],
};
