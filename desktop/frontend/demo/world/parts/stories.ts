// What a visitor can put right, and how to tell that it is done.

import type { Story } from "../contract";
import { textOf } from "../files";
import type { Host } from "../host";

const FULL = 90;

export const fullDisk = (host: string, text: string): Story => ({ host, page: "usage", text, solved: (h) => h.fullest().percent < FULL });

function takesPasswords(h: Host): boolean {
    const file = h.files.find("/etc/ssh/sshd_config");
    return file?.kind === "file" && /^\s*PasswordAuthentication\s+yes/im.test(textOf(file));
}

export const passwordLogins = (host: string, text: string): Story => ({ host, page: "ssh", text, solved: (h) => !takesPasswords(h) });

export const halfRelease = (host: string, version: string, text: string): Story => ({ host, page: "containers", text, solved: (h) => h.containers.some((c) => c.state === "running" && c.image.endsWith(`:${version}`)) });

export const stoppedService = (host: string, service: string, text: string): Story => ({ host, page: "services", text, solved: (h) => h.service(service)?.state === "active" });
