// What web-fra-01 of the made-up fleet listens on (#447), as
// GET /hosts/{id}/listeners answers with sys-net-linux 1.1.0.

const DB = "9f1c4e0b72d3a85f6e1d0c9b8a7f6e5d4c3b2a1908f7e6d5c4b3a2918f7e6d5c";

const listener = (port: number, protocol: string, address: string, user: string, processes: number, owners: object[]) => ({
    protocol,
    family: address.includes(":") ? "ipv6" : "ipv4",
    address,
    port,
    exposure: /^(0\.0\.0\.0|::)$/.test(address) ? "any" : /^(127\.|::1$)/.test(address) ? "loopback" : "address",
    user,
    processes,
    owners,
});

const owner = (pid: number, name: string, user: string, exe: string, command: string, more: object = {}) => ({ pid, ppid: 1, name, user, exe, command, ...more });

const sshd = owner(812, "sshd", "root", "/usr/sbin/sshd", "sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups", { unit: "ssh.service" });
const nginx = owner(1204, "nginx", "root", "/usr/sbin/nginx", "nginx: master process /usr/sbin/nginx -g daemon on; master_process on;", { unit: "nginx.service" });

export function hostListeners(url: URL) {
    const listeners = [
        listener(22, "tcp", "0.0.0.0", "root", 1, [sshd]),
        listener(22, "tcp", "::", "root", 1, [sshd]),
        listener(53, "udp", "127.0.0.53", "systemd-resolve", 1, [
            owner(655, "systemd-resolve", "systemd-resolve", "/usr/lib/systemd/systemd-resolved", "/usr/lib/systemd/systemd-resolved", { unit: "systemd-resolved.service" }),
        ]),
        listener(80, "tcp", "0.0.0.0", "root", 9, [nginx]),
        listener(443, "tcp", "0.0.0.0", "root", 9, [nginx]),
        listener(5432, "tcp", "192.0.2.11", "root", 1, [
            owner(2210, "docker-proxy", "root", "/usr/bin/docker-proxy", "/usr/bin/docker-proxy -proto tcp -host-ip 192.0.2.11 -host-port 5432", {
                unit: "docker.service",
                container_id: DB,
                container_name: "shop-db",
            }),
        ]),
        listener(8000, "tcp", "0.0.0.0", "deploy", 1, [
            { ...owner(48113, "python3", "deploy", "/usr/bin/python3.12", "python3 -m http.server 8000", { unit: "session-41.scope" }), ppid: 48090 },
        ]),
        {
            ...listener(43817, "udp", "0.0.0.0", "_chrony", 1, [owner(701, "chronyd", "_chrony", "/usr/sbin/chronyd", "/usr/sbin/chronyd -F 1", { unit: "chrony.service" })]),
            client_port: true,
        },
        listener(51820, "udp", "0.0.0.0", "root", 0, []),
    ];
    const port = Number(url.searchParams.get("port"));
    const found = port ? listeners.filter((l) => l.port === port) : listeners;
    return {
        host_id: "host-web",
        listeners: found,
        total: found.length,
        owners_supported: true,
        unreadable_processes: 0,
        redaction: "none",
    };
}
