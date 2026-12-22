use super::*;
use crate::item::Tool;
use collector::fake::{allowed, FakeHost};
use collector::host::{ExecOutput, HostError};

const PASSWD: &str = "root:x:0:0::/root:/bin/sh\nann:x:7:7::/home/ann:/bin/sh\n\
    pg:x:9:9::/var/lib/pg:/bin/sh\nnet:x:10:10::/:/sbin/nologin\n";

fn host() -> FakeHost {
    let in_scope = |p: &str| allowed(include_str!("../../plugin.yaml"), p);
    FakeHost::new(in_scope).file("/etc/passwd", PASSWD)
}

fn no_rpm(_: &[String]) -> Result<ExecOutput, HostError> {
    Err(HostError::NotFound)
}

fn all(host: &FakeHost, rpm: Rpm, max_items: usize) -> (Vec<Tool>, Vec<String>) {
    let (mut tools, mut notes) = (Vec::new(), Vec::new());
    let mut cursor = String::new();
    for _ in 0..1000 {
        let req = Request {
            cursor,
            max_items,
            max_bytes: 0,
        };
        let got = collect(host, rpm, &req).unwrap();
        for item in got.items {
            match item {
                Item::Tool(t) => tools.push(*t),
                Item::Warning(w) => notes.push(format!("{} {}", w.code, w.path)),
                Item::Count(_) => {}
            }
        }
        if got.done {
            return (tools, notes);
        }
        cursor = got.next_cursor;
    }
    panic!("not done");
}

/// lines is each tool in short, * for the default.
fn lines(tools: &[Tool]) -> Vec<String> {
    let line = |t: &Tool| {
        let mark = if t.default { "*" } else { "" };
        let text = format!(
            "{} {}{mark} {} {} {}",
            t.tool, t.version, t.source, t.path, t.user
        );
        text.trim_end().to_string()
    };
    tools.iter().map(line).collect()
}

#[test]
fn a_debian_system() {
    let dpkg = |name: &str, version: &str| {
        format!("Package: {name}\nStatus: install ok installed\nArchitecture: amd64\nVersion: {version}\n\n")
    };
    let status: String = [
        dpkg("python3", "3.12.3-0ubuntu2"),
        dpkg("python3-minimal", "3.12.3-0ubuntu2"),
        dpkg("python3.12-minimal", "3.12.3-1ubuntu0.8"),
        dpkg("python3.11-minimal", "3.11.9-1"),
        dpkg("gcc", "4:13.2.0-7"),
        dpkg("gcc-13", "13.3.0-6"),
        dpkg("git", "1:2.43.0-1"),
        dpkg("helm", "3.1-1"),
    ]
    .concat();
    let host = host()
        .file("/var/lib/dpkg/status", &status)
        .link("/usr/bin/python3", "python3.12")
        .file("/usr/bin/python3.12", "x")
        .file("/usr/bin/python3.11", "x")
        .file("/usr/bin/python3.12-config", "x")
        .link("/usr/local/bin/python3", "python3.13")
        .file("/usr/local/bin/python3.13", "x")
        .file(
            "/usr/local/include/python3.13/patchlevel.h",
            "#define PY_VERSION             \t\"3.13.1+\"\n",
        )
        .link("/usr/bin/gcc", "/etc/alternatives/gcc")
        .link("/etc/alternatives/gcc", "/usr/bin/gcc-13")
        .link("/usr/bin/gcc-13", "x86_64-linux-gnu-gcc-13")
        .file("/usr/bin/x86_64-linux-gnu-gcc-13", "x")
        .file("/usr/bin/git", "x")
        .link("/usr/local/bin/node", "/opt/node22/bin/node")
        .file(
            "/opt/node22/include/node/node_version.h",
            "#define NODE_MAJOR_VERSION 22\n#define NODE_MINOR_VERSION 1\n#define NODE_PATCH_VERSION 0\n",
        )
        .file("/usr/local/bin/kubectl", "x")
        .file("/usr/local/go/VERSION", "go1.24.7\n")
        .link("/usr/bin/java", "/etc/alternatives/java")
        .link("/etc/alternatives/java", "/usr/lib/jvm/java-21/bin/java")
        .link("/usr/lib/jvm/default", "java-21")
        .file("/usr/lib/jvm/java-21/release", "JAVA_VERSION=\"21.0.1\"\nOS_ARCH=\"x86_64\"\n")
        .file("/usr/lib/jvm/java-8/release", "JAVA_VERSION=\"1.8.0_402\"\n")
        .link("/usr/bin/dotnet", "/usr/lib/dotnet/dotnet")
        .file("/usr/lib/dotnet/sdk/8.0.100/x", "x")
        .file("/usr/lib/dotnet/sdk/10.0.100/x", "x")
        .file("/usr/lib/dotnet/shared/Microsoft.NETCore.App/8.0.1/x", "x")
        .file("/opt/rbenv/versions/3.3.6/bin/ruby", "x")
        .file("/opt/rbenv/version", "3.3.6");
    let (tools, notes) = all(&host, &no_rpm, 100);
    assert_eq!(
        lines(&tools),
        [
            "go 1.24.7 directory /usr/local/go",
            "java 21.0.1* directory /usr/lib/jvm/java-21",
            "java 1.8.0_402 directory /usr/lib/jvm/java-8",
            "dotnet-sdk 10.0.100* directory /usr/lib/dotnet/sdk/10.0.100",
            "dotnet-sdk 8.0.100 directory /usr/lib/dotnet/sdk/8.0.100",
            "dotnet-runtime 8.0.1 directory /usr/lib/dotnet/shared/Microsoft.NETCore.App/8.0.1",
            "python 3.12.3 package /usr/bin/python3.12",
            "python 3.11.9 package /usr/bin/python3.11",
            "python 3.13.1* program /usr/local/bin/python3.13",
            "node 22.1.0* program /opt/node22/bin/node",
            "git 2.43.0* package /usr/bin/git",
            "kubectl * program /usr/local/bin/kubectl",
            "gcc 13.3.0* package /usr/bin/gcc-13",
            "ruby 3.3.6 rbenv /opt/rbenv/versions/3.3.6",
        ]
    );
    let git = tools.iter().find(|t| t.tool == "git").unwrap();
    assert_eq!(
        (
            git.package.as_str(),
            git.package_version.as_str(),
            git.arch.as_str()
        ),
        ("git", "1:2.43.0-1", "amd64")
    );
    assert!(notes.is_empty(), "{notes:?}");
    assert_eq!(all(&host, &no_rpm, 1).0, tools);
    // No program was opened.
    assert!(!host.opened.borrow().iter().any(|p| p.contains("/bin/")));
}

#[test]
fn a_system_with_rpm() {
    let host = host()
        .link("/usr/sbin", "bin")
        .link("/usr/bin/python3", "python3.14")
        .file("/usr/bin/python3.14", "x")
        .file("/usr/bin/perl", "x");
    let out = "python3\t3.14.0-1.fc43\tx86_64\nperl-base\t2.27-1.fc43\tnoarch\n\
               perl-interpreter\t5.42.0-1.fc43\tx86_64\n";
    let answer = |exit_code: i32| {
        move |args: &[String]| {
            assert_eq!(args[0], "-qa");
            Ok(ExecOutput {
                exit_code,
                stdout: out.into(),
                ..Default::default()
            })
        }
    };
    let (tools, notes) = all(&host, &answer(0), 100);
    let want = [
        "python 3.14.0* package /usr/bin/python3",
        "perl 5.42.0* package /usr/bin/perl",
    ];
    assert_eq!(
        (lines(&tools), notes.len()),
        (want.map(String::from).to_vec(), 0)
    );
    let (tools, notes) = all(&host, &answer(1), 100);
    assert_eq!(
        (tools.len(), notes),
        (2, vec!["rpm /usr/bin/rpm".to_string()])
    );
    assert!(tools
        .iter()
        .all(|t| t.version.is_empty() && t.source == "program"));
}

#[test]
fn version_managers_in_homes() {
    let ann = "/home/ann";
    let rust = "stable-x86_64-unknown-linux-gnu";
    let files = [
        ("/home/ann/.pyenv/versions/3.12.1/bin/python", ""),
        ("/home/ann/.pyenv/versions/3.9.2/bin/python", ""),
        ("/home/ann/.pyenv/version", "3.12\n"),
        ("/home/ann/.nvm/versions/node/v20.9.0/bin/node", ""),
        ("/home/ann/.nvm/versions/node/v20.10.0/bin/node", ""),
        ("/home/ann/.nvm/alias/default", "20\n"),
        ("/home/ann/.local/share/fnm/node-versions/v18.1.0/x", ""),
        ("/home/ann/.volta/tools/image/node/16.1.0/x", ""),
        (
            "/home/ann/.volta/tools/user/platform.json",
            "{\"node\":{\"runtime\":\"16.1.0\"}}",
        ),
        (
            "/home/ann/.rustup/settings.toml",
            "default_toolchain = \"stable-x86_64-unknown-linux-gnu\"\n",
        ),
        ("/home/ann/.sdkman/candidates/java/21.0.1-tem/x", ""),
        (
            "/home/ann/.local/share/uv/python/cpython-3.13.0-linux-x86_64-gnu/x",
            "",
        ),
        ("/home/ann/.asdf/installs/golang/1.22.0/x", ""),
        (
            "/home/ann/.tool-versions",
            "# x\nnodejs 1\ngolang 1.22.0 system\n",
        ),
        ("/home/ann/.local/share/mise/installs/node/22.1.0/x", ""),
        ("/home/ann/.dotnet/sdk/9.0.100/x", ""),
        ("/var/lib/pg/.rbenv/versions/3.1.0/x", ""),
    ];
    let host = files.iter().fold(host(), |h, (path, text)| {
        h.file(path, if text.is_empty() { "x" } else { text })
    });
    let manifest =
        format!("{ann}/.rustup/toolchains/{rust}/lib/rustlib/multirust-channel-manifest.toml");
    let host = host
        .file(&manifest, "[pkg.rustc]\nversion = \"1.97.0 (2d 2026)\"\n")
        .link(
            &format!("{ann}/.local/share/fnm/aliases/default"),
            "/home/ann/.local/share/fnm/node-versions/v18.1.0/installation",
        )
        .link(
            &format!("{ann}/.sdkman/candidates/java/current"),
            "21.0.1-tem",
        )
        .link(
            &format!("{ann}/.local/share/mise/installs/node/22"),
            "./22.1.0",
        );
    let (tools, notes) = all(&host, &no_rpm, 100);
    let short: Vec<_> = tools
        .iter()
        .map(|t| {
            format!(
                "{} {}{} {} {}",
                t.tool,
                t.version,
                if t.default { "*" } else { "" },
                t.source,
                t.user
            )
        })
        .collect();
    assert_eq!(
        short,
        [
            "python 3.12.1* pyenv ann",
            "python 3.9.2 pyenv ann",
            "node 20.10.0* nvm ann",
            "node 20.9.0 nvm ann",
            "node 18.1.0* fnm ann",
            "node 16.1.0* volta ann",
            "rust 1.97.0* rustup ann",
            "java 21.0.1-tem* sdkman ann",
            "python 3.13.0 uv ann",
            "go 1.22.0* asdf ann",
            "node 22.1.0 mise ann",
            "dotnet-sdk 9.0.100 directory ann",
            "ruby 3.1.0 rbenv pg",
        ]
    );
    assert!(notes.is_empty(), "{notes:?}");
}
