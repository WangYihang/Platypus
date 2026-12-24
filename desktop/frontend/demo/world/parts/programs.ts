// Programs that several kinds of hosts run, with the processes that they really have.

import { type Host, type Program } from "../host";
import { complaint, nginxOf } from "../nginx";
import { GB, MB } from "../time";

type Worker = NonNullable<Program["workers"]>[number];

/** The same worker so many times. */
export const times = (count: number, worker: Worker) => Array.from({ length: count }, () => worker);

const wrongIn = (h: Host) => {
    const { problem } = nginxOf(h);
    return problem && complaint(problem);
};

/** Its workers do the work; busy is what each takes. */
export const nginx = (host: Host, busy: number) =>
    host.add({
        name: "nginx.service", description: host.rpm ? "The nginx HTTP and reverse proxy server" : "A high performance web server and a reverse proxy server", ports: [{ port: 80 }, { port: 443 }], check: (h) => wrongIn(h)?.trim(),
        program: { command: "nginx: master process /usr/sbin/nginx", user: "root", cpu: 0.004, memory: 9 * MB, threads: 1, workers: times(host.facts.cores, { command: "nginx: worker process", user: webUser(host), cpu: busy, memory: 46 * MB, threads: 1 }) },
    });
export const webUser = (host: Host) => (host.rpm ? "nginx" : "www-data");
export const NGINX_CONF = "worker_processes auto;\nevents { worker_connections 4096; }\nhttp { include /etc/nginx/conf.d/*.conf; }\n";
/** With the format of the log that the web servers of a shop write. */
export const NGINX_LOGGED = NGINX_CONF.replace("http { ", `http {\n    log_format main '$remote_addr - - [$time_iso8601] "$request" $status $body_bytes_sent';\n    access_log /var/log/nginx/access.log main;\n    `).replace("; }\n", ";\n}\n").replace("4096;\n}", "4096; }");

export const haproxy = (host: Host, config: string) => {
    const command = `/usr/sbin/haproxy -Ws -f ${config}`;
    host.add({ name: "haproxy.service", description: "HAProxy Load Balancer", program: { command, user: "root", cpu: 0.01, memory: 12 * MB, threads: 1, workers: [{ command, user: "haproxy", cpu: 7, memory: 128 * MB, threads: host.facts.cores }] }, ports: [{ port: 80 }, { port: 443 }] });
};

/** Samba and NFS, with a process for each computer that is connected. */
export function fileServer(host: Host, clients: [ip: string, cpu: number][]) {
    const parts: [string, number][] = [["notifyd", 0.05], ["cleanupd", 0.004], ...clients.map(([ip, cpu]): [string, number] => [`client [${ip}]`, cpu])];
    host.add({
        name: host.rpm ? "smb.service" : "smbd.service", description: "Samba SMB Daemon", ports: [{ port: 445 }],
        program: { command: "/usr/sbin/smbd --foreground --no-process-group", user: "root", cpu: 0.05, memory: 21 * MB, threads: 1, workers: parts.map(([what, cpu]) => ({ command: `smbd: ${what}`, user: "root", cpu, memory: (12 + 6 * cpu) * MB, threads: 1 })) },
    });
    const nfsd = { command: "[nfsd]", user: "root", cpu: 0.3, memory: 0, threads: 1 };
    host.add({ name: "nfs-server.service", description: "NFS server and services", program: { ...nfsd, workers: times(7, nfsd) }, ports: [{ port: 2049 }] });
}

/** A program of Java: one process with many threads. */
export const java = (jar: string, user: string, cpu: number, gigabytes: number): Program => ({ command: `/usr/bin/java -Xms${Math.ceil(gigabytes / 2)}g -Xmx${Math.ceil(gigabytes * 1.5)}g -jar ${jar}`, user, cpu, memory: gigabytes * GB, threads: 86 });
