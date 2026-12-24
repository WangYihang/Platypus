import { linux } from "./distribution";
import list from "./opencloudos.txt?raw";

const key = { name: "OpenCloudOS <infrastructure@opencloudos.tech>", fingerprint: "99F4DC2D73F4B6D5DA95D9CFCF86BFE8B1EE0065", path: "/etc/pki/rpm-gpg/RPM-GPG-KEY-OpenCloudOS-9" };

/** The agent finds no family for it. */
export const OPENCLOUDOS = linux({ platform: "opencloudos", family: "", version: "9.6", name: "OpenCloudOS 9.6", kernel: "6.6.119-53.10.oc9.x86_64", arch: "amd64" }, {
    rpm: true, silent: true, list,
    release: 'NAME="OpenCloudOS"\nVERSION="9.6"\nID="opencloudos"\nID_LIKE="opencloudos"\nVERSION_ID="9.6"\nPLATFORM_ID="platform:oc9"\nPRETTY_NAME="OpenCloudOS 9.6"\nANSI_COLOR="0;31"\nCPE_NAME="cpe:/o:opencloudos:opencloudos:9"\nHOME_URL="https://www.opencloudos.org/"\nBUG_REPORT_URL="https://bugs.opencloudos.tech/"\n',
    repositories: () => ["BaseOS", "AppStream", "extras"].map((name) => ({ name, title: `${name} $releasever - $basearch`, url: `https://mirrors.opencloudos.tech/opencloudos/$releasever/${name}/$basearch/os/`, path: "/etc/yum.repos.d/OpenCloudOS.repo", key })),
    from: (name) => (/^(nginx|moby|containerd|runc)/.test(name) ? "AppStream" : "BaseOS"),
});
