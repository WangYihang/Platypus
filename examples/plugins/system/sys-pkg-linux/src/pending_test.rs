use super::*;
use std::cell::RefCell;

/// Answers by the last arguments of a command, and keeps what was run.
#[derive(Default)]
struct Fake {
    answers: Vec<(&'static str, ExecOutput)>,
    user: &'static str,
    dnf: &'static str,
    ran: RefCell<Vec<String>>,
}

impl Fake {
    fn on(mut self, end: &'static str, stdout: &str) -> Self {
        let out = ExecOutput {
            stdout: stdout.into(),
            ..Default::default()
        };
        self.answers.push((end, out));
        self
    }
    fn fails(mut self, end: &'static str, exit_code: i32, stdout: &str, stderr: &str) -> Self {
        let out = ExecOutput {
            exit_code,
            stdout: stdout.into(),
            stderr: stderr.into(),
            ..Default::default()
        };
        self.answers.push((end, out));
        self
    }
}

impl Runner for Fake {
    fn run(&self, c: &Command) -> Result<ExecOutput, String> {
        let line = format!("{} {}", c.path, c.args.join(" "));
        self.ran.borrow_mut().push(line.clone());
        let found = self.answers.iter().find(|(end, _)| line.ends_with(end));
        found
            .map(|(_, o)| o.clone())
            .ok_or(format!("{line}: not there"))
    }
    fn shell(&self, script: &str) -> Option<String> {
        match script {
            "id -u" => Some(self.user.into()),
            "readlink -f /usr/bin/dnf" => Some(self.dnf.into()),
            _ => panic!("{script}"),
        }
    }
}

fn brief(p: &Pending) -> Vec<String> {
    let line = |u: &Update| {
        let mark = format!("{:?} {} {}", u.security, u.severity, u.advisory);
        let versions = format!("{} -> {}", u.installed, u.available);
        format!(
            "{}.{} {versions} {} {}",
            u.name,
            u.arch,
            u.repository,
            mark.trim()
        )
    };
    p.updates.iter().map(line).collect()
}

const POLICY: &str = "Package files:
 100 /var/lib/dpkg/status
     release a=now
 500 http://security.ubuntu.com/ubuntu noble-security/main amd64 Packages
     release v=24.04,o=Ubuntu,a=noble-security,n=noble,l=Ubuntu,c=main,b=amd64
     origin security.ubuntu.com
 500 http://archive.ubuntu.com/ubuntu noble-updates/main amd64 Packages
     release v=24.04,o=Ubuntu,a=noble-updates,n=noble,l=Ubuntu,c=main,b=amd64
 500 http://archive.ubuntu.com/ubuntu noble/main amd64 Packages
     release v=24.04,o=Ubuntu,a=noble,n=noble,l=Ubuntu,c=main,b=amd64
 500 https://download.docker.com/linux/ubuntu noble/stable amd64 Packages
     release o=Docker,a=noble,l=Docker CE,c=stable,b=amd64
";

#[test]
fn apt_finds_the_fix_behind_a_later_version() {
    let list = "Listing...
docker-ce/noble 5:29.2.0-1 amd64 [upgradable from: 5:29.1.0-1]
docker-ce/now 5:29.1.0-1 amd64 [installed,upgradable to: 5:29.2.0-1]

login/noble-updates,noble-security 1:4.13-4ubuntu3.4 amd64 [upgradable from: 1:4.13-4ubuntu3.2]
login/now 1:4.13-4ubuntu3.2 amd64 [installed,upgradable to: 1:4.13-4ubuntu3.4]

tzdata/noble-updates 2026b all [upgradable from: 2026a]
tzdata/now 2026a all [installed,upgradable to: 2026b]
tzdata/noble-security 2025a all

vim/noble-updates 2:9.1.3 amd64 [upgradable from: 2:9.1.1]
vim/noble-security 2:9.1.2 amd64
vim/now 2:9.1.1 amd64 [installed,upgradable to: 2:9.1.3]
";
    let host = Fake::default()
        .on("policy", POLICY)
        .on("--upgradable -a", list)
        .on("dump", "APT::Architecture \"amd64\";\nAPT::Periodic \"\";\nAPT::Periodic::Unattended-Upgrade \"1\";\n");
    let got = pending(&host, Backend::Apt);
    assert_eq!(
        brief(&got),
        [
            "login.amd64 1:4.13-4ubuntu3.2 -> 1:4.13-4ubuntu3.4 noble-updates,noble-security Yes",
            "vim.amd64 2:9.1.1 -> 2:9.1.3 noble-updates Yes",
            // Docker calls its archive noble too, and marks nothing.
            "docker-ce.amd64 5:29.1.0-1 -> 5:29.2.0-1 noble NotMarked",
            // The fix is older than what is installed.
            "tzdata.all 2026a -> 2026b noble-updates No",
        ]
    );
    let totals = (got.updates_total, got.security_total, got.not_marked_total);
    assert_eq!(totals, (4, 2, 1));
    assert_eq!(
        (got.unknown.as_str(), got.security_unknown.as_str()),
        ("", "")
    );
    let settings: Vec<_> = got.settings.into_iter().collect();
    let want = (
        "APT::Periodic::Unattended-Upgrade".to_string(),
        "1".to_string(),
    );
    assert_eq!(settings, [want]);
}

#[test]
fn no_lists_are_not_the_same_as_no_updates() {
    let apt = Fake::default()
        .on(
            "policy",
            "Package files:\n 100 /var/lib/dpkg/status\n     release a=now\n",
        )
        .on("--upgradable -a", "Listing...\n");
    let pacman = Fake::default().fails(
        "-Qu",
        1,
        "",
        "warning: database file for 'core' does not exist (use '-Sy' to download)\n",
    );
    // One of two is missing.
    let apk = Fake::default().fails(
        "--upgradable", 0, "zlib-1.4-r0 x86_64 {zlib} (Zlib) [upgradable from: zlib-1.3.2-r1]\n",
        "WARNING: opening from cache https://dl-cdn.alpinelinux.org/alpine/v3.22/main: No such file or directory\n",
    );
    for (host, manager) in [
        (apt, Backend::Apt),
        (pacman, Backend::Pacman),
        (apk, Backend::Apk),
    ] {
        let got = pending(&host, manager);
        assert_eq!(
            (got.unknown.as_str(), got.updates_total),
            (NO_LISTS, 0),
            "{manager:?}"
        );
    }
    let dnf = Fake::default().fails(
        "--upgrades",
        1,
        "",
        "Error: Cache-only enabled but no cache for 'baseos'\n",
    );
    let got = pending(&dnf, Backend::Dnf);
    assert_eq!(
        got.unknown,
        "dnf: exit code 1: Error: Cache-only enabled but no cache for 'baseos'"
    );
    let zypper = Fake::default().fails(
        "list-updates",
        7,
        "<stream>\n<message type=\"error\">System management is locked</message>\n</stream>\n",
        "",
    );
    let got = pending(&zypper, Backend::Zypper);
    assert_eq!(
        got.unknown,
        "zypper: exit code 7: System management is locked"
    );
}

#[test]
fn zypper_without_a_list_is_not_known() {
    let host = Fake::default().fails("list-updates", 106, "<stream/>", "");
    assert_eq!(pending(&host, Backend::Zypper).unknown, NO_LISTS);
    let host =
        Fake::default()
            .on("list-updates", "<stream/>")
            .fails("list-patches", 106, "<stream/>", "");
    let got = pending(&host, Backend::Zypper);
    assert_eq!(
        (got.unknown.as_str(), got.security_unknown.as_str()),
        ("", NO_LISTS)
    );
}

#[test]
fn nothing_to_update_is_known() {
    let host = Fake::default()
        .on("policy", POLICY)
        .on("--upgradable -a", "Listing...\n");
    let got = pending(&host, Backend::Apt);
    assert_eq!(
        (got.unknown.as_str(), got.security_unknown.as_str()),
        ("", "")
    );
    let host = Fake::default().fails("-Qu", 1, "", "");
    let got = pending(&host, Backend::Pacman);
    assert_eq!(
        (got.unknown.as_str(), got.security_unknown.as_str()),
        ("", NEVER_MARKED)
    );
}

const DNF_UPGRADES: &str = "Available Upgrades
expat.x86_64                2.5.0-9.el9_9.11    baseos
a-package-with-a-very-long-name-that-fills-the-line.noarch
                            1.0-2.el9           epel
rocky-repos.noarch          9.9-1.1.el9         baseos
vim-minimal.x86_64          2:8.2.2637-44.el9_9 baseos
Obsoleting Packages
new.x86_64                  1-1                 baseos
    old.x86_64              1-0                 @System
";

#[test]
fn dnf4_takes_the_worst_advisory() {
    let host = Fake::default()
        .on("list --upgrades", DNF_UPGRADES)
        .on(
            "--updates",
            "RLSA-2026:1 Moderate/Sec.  expat-2.5.0-9.el9_9.8.x86_64
RLSA-2026:2 Important/Sec. expat-2.5.0-9.el9_9.11.x86_64
RLBA-2026:3 bugfix         expat-2.5.0-9.el9_9.11.x86_64
RLBA-2026:4 bugfix         vim-minimal-2:8.2.2637-44.el9_9.x86_64
",
        )
        .on(
            "%{ARCH}\\t%{SOURCERPM}\\n",
            "expat\t2.5.0-5.el9\tx86_64\nvim-minimal\t2:8.2.2637-21.el9\tx86_64\n",
        )
        .on(
            "%{PUBKEYS}\\n",
            ">350d275d\nxsFN\nBGJ5\n\n>8483c65d\nQUJD\n",
        );
    let got = pending(&host, Backend::Dnf);
    assert_eq!(
        brief(&got),
        [
            "expat.x86_64 2.5.0-5.el9 -> 2.5.0-9.el9_9.11 baseos Yes important RLSA-2026:2",
            "a-package-with-a-very-long-name-that-fills-the-line.noarch  -> 1.0-2.el9 epel NotMarked",
            "rocky-repos.noarch  -> 9.9-1.1.el9 baseos NotMarked",
            "vim-minimal.x86_64 2:8.2.2637-21.el9 -> 2:8.2.2637-44.el9_9 baseos No  RLBA-2026:4",
        ]
    );
    let keys: Vec<_> = got
        .keys
        .iter()
        .map(|k| (k.id.as_str(), k.public_key.as_str()))
        .collect();
    assert_eq!(keys, [("350d275d", "xsFNBGJ5"), ("8483c65d", "QUJD")]);
    // Without -C it would connect.
    let ran = host.ran.borrow();
    let dnf = ran
        .iter()
        .filter(|c| c.contains("dnf") && !c.ends_with("--version"));
    assert!(
        dnf.clone().count() == 2 && dnf.clone().all(|c| c.contains(" -C ")),
        "{ran:?}"
    );
}

#[test]
fn dnf5_needs_root() {
    let host = |user| {
        let host = Fake::default()

            // It writes the heading in lower case.
            .on("list --upgrades", "Available upgrades\ntzdata.noarch 2026f-1.fc43 updates\nzchunk-libs.x86_64 1.5.5-1.fc43 updates\n")
            .on("--json", r#"[{"name":"FEDORA-1","type":"security","severity":"Moderate","nevra":"zchunk-libs-1.5.5-1.fc43.x86_64","buildtime":""},
                {"name":"FEDORA-2","type":"enhancement","severity":"None","nevra":"tzdata-2026f-1.fc43.noarch","buildtime":""}]"#);
        Fake {
            user,
            dnf: "/usr/bin/dnf5",
            ..host
        }
    };
    let got = pending(&host("0"), Backend::Dnf);
    assert_eq!(
        brief(&got),
        [
            "zchunk-libs.x86_64  -> 1.5.5-1.fc43 updates Yes moderate FEDORA-1",
            "tzdata.noarch  -> 2026f-1.fc43 updates No  FEDORA-2",
        ]
    );
    let fake = host("998");
    let got = pending(&fake, Backend::Dnf);
    assert!(
        got.unknown.contains("run the agent as root"),
        "{}",
        got.unknown
    );
    assert!(!fake.ran.borrow().iter().any(|c| c.contains("--upgrades")));
}

#[test]
fn updates_stay_when_the_advisories_fail() {
    let host = Fake::default().on("list --upgrades", DNF_UPGRADES).fails(
        "--updates",
        1,
        "",
        "metadata already locked by 7\n",
    );
    let got = pending(&host, Backend::Dnf);
    assert_eq!(
        (got.updates_total, got.security_total, got.not_marked_total),
        (4, 0, 4)
    );
    assert_eq!(
        got.security_unknown,
        "dnf: exit code 1: metadata already locked by 7"
    );
}

#[test]
fn zypper_counts_patches() {
    let updates = r#"<update-list>
<update kind="package" name="vim-data" edition="9.2-1" arch="noarch" edition-old="9.1-1"><summary>Files for vim &amp; gvim</summary><source url="http://u:p@example.com/" alias="repo-sle-update"/></update><update kind="package" name="wget" edition="1.20.3-19" arch="x86_64" edition-old="1.20.3-17"><summary/><source url="x" alias="a &quot;b&quot;"/></update></update-list>"#;
    let patch = |name: &str, status: &str, category: &str, severity: &str| {
        format!("<update kind=\"patch\" name=\"{name}\" edition=\"1\" status=\"{status}\" category=\"{category}\" severity=\"{severity}\"><source url=\"x\" alias=\"y\"/></update>\n")
    };
    let patches = [
        patch("SUSE-1", "needed", "security", "moderate"),
        patch("SUSE-2", "needed", "recommended", "important"),
        patch("SUSE-3", "needed", "security", "important"),
        patch("SUSE-4", "not-needed", "security", "critical"),
    ];
    let host = Fake::default()
        .on("list-updates", updates)
        .on("list-patches", &patches.concat());
    let got = pending(&host, Backend::Zypper);
    assert_eq!(
        brief(&got),
        [
            "vim-data.noarch 9.1-1 -> 9.2-1 repo-sle-update NotMarked",
            "wget.x86_64 1.20.3-17 -> 1.20.3-19 a \"b\" NotMarked",
        ]
    );
    let names: Vec<_> = got
        .patches
        .iter()
        .map(|p| (p.name.as_str(), p.severity.as_str()))
        .collect();
    assert_eq!(names, [("SUSE-3", "important"), ("SUSE-1", "moderate")]);
    assert_eq!((got.security_total, got.not_marked_total), (2, 0));
    assert!(!serde_json::to_string(&got).unwrap().contains("u:p@"));
    // As root it would connect.
    let ran = |user| {
        let host = Fake {
            user,
            ..Default::default()
        };
        pending(&host, Backend::Zypper);
        host.ran.take().remove(0)
    };
    let args = "--non-interactive --no-refresh --xmlout list-updates";
    let nobody = "--reuid=65534 --regid=65534 --clear-groups";
    assert_eq!(
        ran("0"),
        format!("/usr/bin/setpriv {nobody} /usr/bin/zypper {args}")
    );
    assert_eq!(ran("998"), format!("/usr/bin/zypper {args}"));
}

#[test]
fn pacman_and_apk() {
    let host = Fake::default().on(
        "-Qu",
        "krb5 1.22.4-1 -> 1.22.5-1\nlinux 6.7-1 -> 6.8-1 [ignored]\nbad\n",
    );
    let got = pending(&host, Backend::Pacman);
    assert_eq!(
        brief(&got),
        [
            "krb5. 1.22.4-1 -> 1.22.5-1  NotMarked",
            "linux. 6.7-1 -> 6.8-1  NotMarked"
        ]
    );
    let host = Fake::default().on(
        "--upgradable",
        "busybox-binsh-1.37.0-r24 x86_64 {busybox} (GPL-2.0-only) [upgradable from: busybox-binsh-1.37.0-r20]\n",
    );
    let got = pending(&host, Backend::Apk);
    assert_eq!(
        brief(&got),
        ["busybox-binsh.x86_64 1.37.0-r20 -> 1.37.0-r24  NotMarked"]
    );
    assert_eq!(got.security_unknown, NEVER_MARKED);
}

#[test]
fn many_updates_are_counted_and_the_fixes_kept() {
    let line = |i: usize| {
        let archive = if i == 4999 {
            "noble-security"
        } else {
            "noble-updates"
        };
        format!("p{i}/{archive} 2 amd64 [upgradable from: 1]\n\n")
    };
    let list: String = (0..5000).map(line).collect();
    let host = Fake::default()
        .on("policy", POLICY)
        .on("--upgradable -a", &list);
    let got = pending(&host, Backend::Apt);
    assert_eq!(
        (got.updates.len(), got.updates_total, got.security_total),
        (MAX_UPDATES, 5000, 1)
    );
    assert_eq!(got.updates[0].name, "p4999");
    // The reply has to fit a message of 1 MiB, with keys of 300 kB.
    assert!(serde_json::to_vec(&got).unwrap().len() < 600_000);
}

#[test]
fn output_that_was_cut_is_not_an_answer() {
    let mut host = Fake::default()
        .on("policy", POLICY)
        .on("--upgradable -a", "x");
    host.answers[1].1.stdout_truncated = true;
    let got = pending(&host, Backend::Apt);
    assert_eq!(got.unknown, "the package manager printed too much");
}
