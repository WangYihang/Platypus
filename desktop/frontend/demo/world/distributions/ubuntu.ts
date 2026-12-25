import { linux } from "./distribution";
import list from "./ubuntu.txt?raw";

const key = { name: "Ubuntu Archive Automatic Signing Key (2018) <ftpmaster@ubuntu.com>", fingerprint: "F6ECB3762474EDA9D21B7022871920D1991BC93C", path: "/usr/share/keyrings/ubuntu-archive-keyring.gpg" };

export const UBUNTU = linux({ platform: "ubuntu", family: "debian", version: "24.04", name: "Ubuntu 24.04.4 LTS", kernel: "6.8.0-155-generic", arch: "amd64" }, {
    rpm: false, list, kernels: ["6.8.0-155", "6.8.0-155.155", "6.8.0-163", "6.8.0-163.163"],
    release: 'PRETTY_NAME="Ubuntu 24.04.4 LTS"\nNAME="Ubuntu"\nVERSION_ID="24.04"\nVERSION="24.04.4 LTS (Noble Numbat)"\nVERSION_CODENAME=noble\nID=ubuntu\nID_LIKE=debian\n',
    repositories: () => ["noble", "noble-updates", "noble-security"].map((suite) => ({ name: `${suite} main universe`, url: "https://mirror.example.com/ubuntu/", path: "/etc/apt/sources.list.d/ubuntu.sources", key })),
    from: () => "noble-updates",
});
