import type { OnlineShop } from "../../world/parts/online_shop";
import { DEPLOYED, DEPLOYED_API, NEW_VERSION, NGINX_CHANGED, OLD_VERSION } from "./events";
import { NAME } from "./name";
import { LI } from "./people";

export const MALL: OnlineShop = {
    name: "mall", title: `${NAME}商城`, domain: "mall.example.com", by: LI, order: 73_508,
    from: OLD_VERSION, to: NEW_VERSION, deployed: DEPLOYED, deployedApi: DEPLOYED_API, nginxChanged: NGINX_CHANGED,
    texts: { deploy: (host) => `发布 ${NEW_VERSION} 到 ${host}`, nginx: "调整商品图片上传大小限制", comment: "商品图片上传大小限制" },
    api: "198.51.100.21", database: "postgres://mall:not-a-real-password@198.51.100.31:5432/mall", web: [["web-01", "198.51.100.11"], ["web-02", "198.51.100.12"]],
};
