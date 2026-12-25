import { linux } from "./distribution";
import list from "./openeuler.txt?raw";

const key = { name: "openeuler <openeuler@compass-ci.com>", fingerprint: "8AA16BF9F2CA5244010DCA963B477C60B675600B", path: "/etc/pki/rpm-gpg/RPM-GPG-KEY-openEuler" };

/** The agent finds no family for it. */
export const OPENEULER = linux({ platform: "openeuler", family: "", version: "24.03", name: "openEuler 24.03 (LTS-SP3)", kernel: "6.6.0-145.3.36.167.oe2403sp3.x86_64", arch: "amd64" }, {
    rpm: true, list,
    release: 'NAME="openEuler"\nVERSION="24.03 (LTS-SP3)"\nID="openEuler"\nVERSION_ID="24.03"\nPRETTY_NAME="openEuler 24.03 (LTS-SP3)"\nANSI_COLOR="0;31"\n',
    repositories: () => ["OS", "everything", "EPOL", "update"].map((name) => ({ name, title: name, url: `https://repo.openeuler.org/openEuler-24.03-LTS-SP3/${name === "EPOL" ? "EPOL/main" : name}/$basearch/`, path: "/etc/yum.repos.d/openEuler.repo", key })),
    from: () => "update",
});
