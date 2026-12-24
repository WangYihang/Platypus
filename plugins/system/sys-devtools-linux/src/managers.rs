//! What version managers have installed. None of them is started.

use crate::item::{Source, Tool};
use crate::system::{read, versions, DOTNET_PARTS};
use crate::version::{pick, quoted, rustc};
use collector::host::{read_file, stat_file, Host};

const MAX_MANIFEST: usize = 256 << 10;

/// Where a manager keeps which version a plain name means.
enum Setting {
    None,
    /// A file with the version alone.
    File(&'static str),
    /// A link to the version.
    Link(&'static str),
    /// The one in settings.toml of rustup.
    Rustup,
    /// The one in platform.json of Volta.
    Volta,
    /// The line of the tool in ~/.tool-versions.
    ToolVersions(&'static str),
}

struct Manager {
    name: &'static str,
    tool: &'static str,
    /// The manager's directory in a home, and that of the versions in it.
    root: &'static str,
    versions: &'static str,
    setting: Setting,
}

const fn manager(
    name: &'static str,
    tool: &'static str,
    root: &'static str,
    versions: &'static str,
    setting: Setting,
) -> Manager {
    Manager {
        name,
        tool,
        root,
        versions,
        setting,
    }
}

const ASDF: &str = ".asdf";
const MISE: &str = ".local/share/mise";
use Setting::{File, Link, None as Unknown, Rustup, ToolVersions, Volta};

const MANAGERS: &[Manager] = &[
    manager("pyenv", "python", ".pyenv", "versions", File("version")),
    manager("rbenv", "ruby", ".rbenv", "versions", File("version")),
    manager("goenv", "go", ".goenv", "versions", File("version")),
    manager(
        "nvm",
        "node",
        ".nvm",
        "versions/node",
        File("alias/default"),
    ),
    manager(
        "fnm",
        "node",
        ".local/share/fnm",
        "node-versions",
        Link("aliases/default"),
    ),
    manager("volta", "node", ".volta", "tools/image/node", Volta),
    manager("rustup", "rust", ".rustup", "toolchains", Rustup),
    manager(
        "sdkman",
        "java",
        ".sdkman",
        "candidates/java",
        Link("candidates/java/current"),
    ),
    manager("uv", "python", ".local/share/uv", "python", Unknown),
    manager(
        "asdf",
        "python",
        ASDF,
        "installs/python",
        ToolVersions("python"),
    ),
    manager(
        "asdf",
        "node",
        ASDF,
        "installs/nodejs",
        ToolVersions("nodejs"),
    ),
    manager(
        "asdf",
        "go",
        ASDF,
        "installs/golang",
        ToolVersions("golang"),
    ),
    manager("asdf", "ruby", ASDF, "installs/ruby", ToolVersions("ruby")),
    manager("asdf", "java", ASDF, "installs/java", ToolVersions("java")),
    manager("asdf", "rust", ASDF, "installs/rust", ToolVersions("rust")),
    manager(
        "asdf",
        "kubectl",
        ASDF,
        "installs/kubectl",
        ToolVersions("kubectl"),
    ),
    manager("asdf", "helm", ASDF, "installs/helm", ToolVersions("helm")),
    manager(
        "asdf",
        "terraform",
        ASDF,
        "installs/terraform",
        ToolVersions("terraform"),
    ),
    manager("mise", "python", MISE, "installs/python", Unknown),
    manager("mise", "node", MISE, "installs/node", Unknown),
    manager("mise", "go", MISE, "installs/go", Unknown),
    manager("mise", "ruby", MISE, "installs/ruby", Unknown),
    manager("mise", "java", MISE, "installs/java", Unknown),
    manager("mise", "rust", MISE, "installs/rust", Unknown),
    manager("mise", "kubectl", MISE, "installs/kubectl", Unknown),
    manager("mise", "helm", MISE, "installs/helm", Unknown),
    manager("mise", "terraform", MISE, "installs/terraform", Unknown),
];
/// Where managers are when they serve everybody: /opt/rbenv.
const SHARED: &[&str] = &["/opt", "/usr/local"];

/// home adds what the managers in a home have.
pub fn home(host: &dyn Host, src: &mut Source, home: &str, user: &str) {
    for m in MANAGERS {
        let root = format!("{home}/{}", m.root);
        installed(host, src, m, &root, home, user);
    }
    for (tool, part) in DOTNET_PARTS {
        for version in versions(src, &format!("{home}/.dotnet/{part}")) {
            src.push(Tool {
                tool,
                path: format!("{home}/.dotnet/{part}/{version}"),
                version,
                source: "directory",
                user: user.to_string(),
                ..Default::default()
            });
        }
    }
}

/// shared adds those outside homes. Which version is used there is what PATH
/// says, not the manager.
pub fn shared(host: &dyn Host, src: &mut Source) {
    for dir in SHARED {
        for m in MANAGERS.iter().filter(|m| !m.root.contains('/')) {
            let root = format!("{dir}/{}", m.root.trim_start_matches('.'));
            let quiet = Manager {
                setting: Unknown,
                ..*m
            };
            installed(host, src, &quiet, &root, "", "");
        }
    }
}

fn installed(host: &dyn Host, src: &mut Source, m: &Manager, root: &str, home: &str, user: &str) {
    let dir = format!("{root}/{}", m.versions);
    let names = versions(src, &dir);
    if names.is_empty() {
        return;
    }
    let names: Vec<&str> = names.iter().map(String::as_str).collect();
    let wanted = m.setting.read(src, root, home).unwrap_or_default();
    let default = pick(&names, &wanted);
    for name in &names {
        let path = format!("{dir}/{name}");
        let version = version(host, m, &path, name);
        src.push(Tool {
            tool: m.tool,
            version,
            path,
            source: m.name,
            user: user.to_string(),
            default: default == Some(*name),
            ..Default::default()
        });
    }
}

/// version is the name of the directory, or what is in it.
fn version(host: &dyn Host, m: &Manager, path: &str, name: &str) -> String {
    match m.name {
        "rustup" => {
            let file = format!("{path}/lib/rustlib/multirust-channel-manifest.toml");
            // It is about 1 MiB; rustc comes early.
            let read =
                stat_file(host, &file).and_then(|st| read_file(host, &file, st.size, MAX_MANIFEST));
            let text = read.map(|(data, _)| data).unwrap_or_default();
            rustc(&String::from_utf8_lossy(&text))
                .unwrap_or(name)
                .to_string()
        }
        // cpython-3.12.1-linux-x86_64-gnu
        "uv" => name.split('-').nth(1).unwrap_or(name).to_string(),
        _ => name.strip_prefix('v').unwrap_or(name).to_string(),
    }
}

impl Setting {
    fn read(&self, src: &mut Source, root: &str, home: &str) -> Option<String> {
        match self {
            Unknown => None,
            File(name) => {
                let text = read(src, &format!("{root}/{name}"))?;
                text.lines().next().map(str::to_string)
            }
            Link(name) => {
                let target = src.link(&format!("{root}/{name}"))?;
                // fnm's leads into the version: .../v20.1.0/installation.
                let target = target.trim_end_matches("/installation");
                target.rsplit('/').next().map(str::to_string)
            }
            Rustup => {
                let text = read(src, &format!("{root}/settings.toml"))?;
                quoted(&text, "default_toolchain = ").map(str::to_string)
            }
            Volta => {
                let text = read(src, &format!("{root}/tools/user/platform.json"))?;
                let json: serde_json::Value = serde_json::from_str(&text).ok()?;
                json["node"]["runtime"].as_str().map(str::to_string)
            }
            ToolVersions(tool) => {
                let text = read(src, &format!("{home}/.tool-versions"))?;
                let mut lines = text.lines().map(str::split_whitespace);
                let version = lines.find_map(|mut l| (l.next() == Some(tool)).then(|| l.next()));
                version?.map(str::to_string)
            }
        }
    }
}
