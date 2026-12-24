import { describe, expect, it } from "vitest";

import "../worlds/shop/open";
import { complaint, nginxOf } from "./nginx";
import { hostByID } from "./world";

const FILE = "/etc/nginx/conf.d/shop.conf";
const web = hostByID("host-web-01")!;
const right = new TextDecoder().decode(web.files.file(FILE).data);

// The messages are those of nginx 1.24 for the same files.
describe("the configuration of nginx", () => {
    it("is right at first", () => expect(nginxOf(web).problem).toBeUndefined());
    it.each([
        ["listen 443 ssl;", "lisen 443 ssl;", 'unknown directive "lisen" in /etc/nginx/conf.d/shop.conf:2'],
        ["size 20m;", "size 20m", 'directive "client_max_body_size" is not terminated by ";" in /etc/nginx/conf.d/shop.conf:7'],
        ["size 20m;", "size 20x;", '"client_max_body_size" directive invalid value in /etc/nginx/conf.d/shop.conf:6'],
        ["    }\n}\n", "    }\n", 'unexpected end of file, expecting "}" in /etc/nginx/conf.d/shop.conf:11'],
        ["    }\n}\n", "    }\n}\n}\n", 'unexpected "}" in /etc/nginx/conf.d/shop.conf:12'],
        ["ssl/shop.pem", "ssl/new.pem", 'cannot load certificate "/etc/nginx/ssl/new.pem": BIO_new_file() failed (SSL: error:80000002:system library::No such file or directory:calling fopen(/etc/nginx/ssl/new.pem, r) error:10000080:BIO routines::no such file)'],
        [".com;", ".com", 'no "ssl_certificate" is defined for the "listen ... ssl" directive in /etc/nginx/conf.d/shop.conf:1'],
    ])("with %j as %j", (from, to, said) => {
        web.files.write(FILE, right.replace(from, to));
        expect(complaint(nginxOf(web).problem!)).toBe(`nginx: [emerg] ${said}\n`);
        web.files.write(FILE, right);
    });
    it("keeps nginx from starting again when it is wrong", () => {
        const nginx = web.service("nginx")!;
        web.files.write(FILE, "server {");
        web.stop(nginx);
        expect([web.start(nginx), nginx.state]).toEqual([false, "failed"]);
        web.files.write(FILE, right);
        expect([web.start(nginx), nginx.state]).toEqual([true, "active"]);
    });
});
