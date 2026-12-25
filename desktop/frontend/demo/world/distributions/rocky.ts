import { linux } from "./distribution";
import list from "./rocky.txt?raw";

const key = { name: "Rocky Enterprise Software Foundation - Release key 2022 <releng@rockylinux.org>", fingerprint: "21CB256AE16FC54C6E652949702D426D350D275D", path: "/etc/pki/rpm-gpg/RPM-GPG-KEY-Rocky-9" };

export const ROCKY = linux({ platform: "rocky", family: "rhel", version: "9.9", name: "Rocky Linux 9.9 (Blue Onyx)", kernel: "5.14.0-741.35.1.el9_9.x86_64", arch: "amd64" }, {
    rpm: true, list,
    release: 'NAME="Rocky Linux"\nVERSION="9.9 (Blue Onyx)"\nID="rocky"\nID_LIKE="rhel centos fedora"\nVERSION_ID="9.9"\nPLATFORM_ID="platform:el9"\nPRETTY_NAME="Rocky Linux 9.9 (Blue Onyx)"\n',
    repositories: () => ["baseos", "appstream", "extras"].map((name) => ({ name, title: `Rocky Linux $releasever - ${name}`, url: `https://mirrors.rockylinux.org/mirrorlist?arch=$basearch&repo=${name}-$releasever`, path: "/etc/yum.repos.d/rocky.repo", key })),
    from: () => "baseos",
});
