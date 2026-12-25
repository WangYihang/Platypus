import { linux } from "./distribution";
import list from "./anolis.txt?raw";

const key = { name: "Anolis OS <os@openanolis.org>", fingerprint: "F87DB6522967855E986F840C619140084873F7C5", path: "/etc/pki/rpm-gpg/RPM-GPG-KEY-ANOLIS" };

export const ANOLIS = linux({ platform: "anolis", family: "anolis", version: "8.10", name: "Anolis OS 8.10", kernel: "4.18.0-553.180.1.0.1.an8.x86_64", arch: "amd64" }, {
    rpm: true, list,
    release: 'NAME="Anolis OS"\nVERSION="8.10"\nID="anolis"\nID_LIKE="rhel fedora centos"\nVERSION_ID="8.10"\nPLATFORM_ID="platform:an8"\nPRETTY_NAME="Anolis OS 8.10"\nANSI_COLOR="0;31"\nHOME_URL="https://openanolis.cn/"\n',
    // Its own file has plain http; the administrators changed that.
    repositories: () => ["BaseOS", "AppStream", "Extras"].map((name) => ({ name, title: `AnolisOS-$releasever - ${name}`, url: `https://mirrors.openanolis.cn/anolis/$releasever/${name}/$basearch/os`, path: `/etc/yum.repos.d/AnolisOS-${name}.repo`, key })),
    from: (name) => (/^(java|nginx|postgresql|tzdata-java)/.test(name) ? "AppStream" : "BaseOS"),
});
