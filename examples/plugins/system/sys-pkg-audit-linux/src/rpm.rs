//! The repositories of dnf, yum and zypper.

use crate::ini::{self, words, Section};
use crate::item::{short, Repository, Signed, Source};

/// Those that hold for all repositories, the most important first.
#[derive(Default)]
pub struct Defaults {
    sections: Vec<Section>,
    zypper: bool,
}

impl Defaults {
    /// read has those of the package manager that uses the file at path.
    pub fn read(src: &mut Source, path: &str) -> Self {
        let zypper = path.starts_with("/etc/zypp/");
        let mut files = Vec::new();
        if zypper {
            files.push("/etc/zypp/zypp.conf".to_string());
        } else {
            files.extend(["/etc/dnf/dnf.conf".to_string(), "/etc/yum.conf".to_string()]);
            for dir in ["/etc/dnf/libdnf5.conf.d", "/usr/share/dnf5/libdnf.conf.d"] {
                let names = src.list(dir, 100).into_iter().rev().map(|e| e.name);
                files.extend(names.map(|n| format!("{dir}/{n}")));
            }
        }
        let mut sections = Vec::new();
        for file in files.iter().filter(|f| f.ends_with(".conf")) {
            if let Some(text) = src.file(file).and_then(|st| src.text(file, &st)) {
                let main = ini::parse(&text, true).into_iter();
                sections.extend(main.filter(|s| s.name == "main"));
            }
        }
        Defaults { sections, zypper }
    }

    /// signed returns whether packages must be signed, and the setting that
    /// says no. A signature of the list counts too, as it has the checksums of
    /// the packages.
    fn signed(&self, repo: &Section) -> (Signed, String) {
        let general = |key: &str| self.sections.iter().find_map(|s| s.flag(key));
        let flag = |key: &str| repo.flag(key).or_else(|| general(key));
        let check = if self.zypper {
            // On its own it turns on what gpgcheck turned off.
            let packages = flag("pkg_gpgcheck").filter(|on| *on);
            packages.or(flag("gpgcheck")).or(Some(true))
        } else {
            // dnf 5 calls it pkg_gpgcheck.
            let own = repo.flag("gpgcheck").or(repo.flag("pkg_gpgcheck"));
            own.or(general("pkg_gpgcheck")).or(general("gpgcheck"))
        };
        if check == Some(true) || flag("repo_gpgcheck") == Some(true) {
            return (Signed::Yes, String::new());
        }
        match check {
            Some(_) => (Signed::No, "gpgcheck=0".to_string()),
            None => (Signed::NotKnown, String::new()),
        }
    }
}

pub fn parse(path: &str, text: &str, defaults: &Defaults) -> Vec<Repository> {
    let sections = ini::parse(text, true);
    let repos = sections.iter().filter(|s| s.name != "main");
    repos.map(|s| repository(path, s, defaults)).collect()
}

fn repository(path: &str, s: &Section, defaults: &Defaults) -> Repository {
    let (signed, setting) = defaults.signed(s);
    let mut repo = Repository {
        manager: if defaults.zypper { "zypper" } else { "dnf" },
        name: short(&s.name),
        enabled: s.flag("enabled").unwrap_or(true),
        signed,
        setting,
        path: path.to_string(),
        line: s.line,
        ..Default::default()
    };
    if s.flag("sslverify") == Some(false) && repo.setting.is_empty() {
        repo.setting = "sslverify=0".to_string();
    }
    for key in ["baseurl", "mirrorlist", "metalink"] {
        for url in words(s.get(key).unwrap_or_default()) {
            repo.add_url(url);
        }
    }
    // A key may come from an address with a login.
    let keys = words(s.get("gpgkey").unwrap_or_default()).take(20);
    repo.keys = keys.map(|k| short(&crate::url::clean(k).0)).collect();
    let login = ["username", "password", "sslclientkey"];
    repo.login |= login.iter().any(|k| s.get(k).is_some());
    repo
}

#[cfg(test)]
mod tests {
    use super::*;

    fn defaults(main: &str, zypper: bool) -> Defaults {
        let sections = ini::parse(&format!("[main]\n{main}"), true);
        Defaults { sections, zypper }
    }

    #[test]
    fn a_repository_of_dnf() {
        let text = "[main]
gpgcheck=0
# a comment
[epel]
name=Extra Packages - $basearch
baseurl=https://a.example.com/$releasever,
        http://b.example.com/
username=alice
password=secret1
proxy_password=secret2
gpgkey=file:///etc/pki/rpm-gpg/KEY https://u:secret3@k.example.com/key
[off]
enabled=0
metalink=https://m.example.com/metalink?repo=a&token=secret4
sslverify=0
";
        let got = parse("/r", text, &defaults("gpgcheck=1", false));
        assert_eq!(got.len(), 2);
        let (epel, off) = (&got[0], &got[1]);
        assert_eq!(
            epel.urls,
            ["https://a.example.com/$releasever", "http://b.example.com/"]
        );
        assert!(epel.login && epel.plain_http && epel.enabled && epel.signed == Signed::Yes);
        assert_eq!(
            epel.keys,
            ["file:///etc/pki/rpm-gpg/KEY", "https://k.example.com/key"]
        );
        assert_eq!((off.enabled, off.login, off.line), (false, false, 12));
        assert_eq!(
            (off.setting.as_str(), off.urls[0].as_str()),
            ("sslverify=0", "https://m.example.com/metalink")
        );
        assert!(!serde_json::to_string(&got).unwrap().contains("secret"));
    }

    #[test]
    fn who_must_sign() {
        use Signed::*;
        for (repo, main, zypper, want) in [
            ("", "", false, NotKnown),
            ("", "gpgcheck=1", false, Yes),
            ("", "pkg_gpgcheck=True", false, Yes),
            ("gpgcheck=0", "gpgcheck=1", false, No),
            ("gpgcheck=0\nrepo_gpgcheck=1", "", false, Yes),
            ("gpgcheck=1", "gpgcheck=0", false, Yes),
            ("gpgcheck=0", "pkg_gpgcheck=1", false, No),
            ("", "", true, Yes),
            ("", "gpgcheck = off", true, No),
            ("gpgcheck=0", "", true, No),
            ("gpgcheck=0\npkg_gpgcheck=1", "", true, Yes),
        ] {
            let got = parse("/r", &format!("[a]\n{repo}\n"), &defaults(main, zypper));
            assert_eq!(got[0].signed, want, "{repo:?} {main:?} {zypper}");
        }
    }
}
