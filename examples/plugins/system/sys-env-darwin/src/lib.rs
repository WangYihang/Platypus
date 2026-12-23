//! sys-env-darwin: sys-env-linux for macOS. Processes come from ps, as there
//! is no /proc.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::env::{self, unquote, FilePage, Process, ProcessPage, Request, Target, Variables};
use collector::homes::homes;
use collector::host::{ExecOutput, Host, HostError};
use collector::text::decode;
use std::collections::HashMap;

const PS: &str = "/bin/ps";
/// Above what the arguments and variables of all processes take.
const MAX_OUTPUT: usize = 12 << 20;
const MAX_PLISTS: usize = 10_000;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use collector::env::Request;
    use collector::wasm::{exec, WasmHost};
    use extism_pdk::*;

    fn run(args: &[&str]) -> Result<collector::host::ExecOutput, collector::host::HostError> {
        let args: Vec<_> = args.iter().map(|a| a.to_string()).collect();
        // Without a locale ps writes letters beyond ASCII as codes.
        let env = [("LC_ALL", "en_US.UTF-8")];
        exec(crate::PS, &args, &env, 8_000, crate::MAX_OUTPUT)
    }

    #[plugin_fn]
    pub fn collect_env(req: Json<Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::processes(&req.0, &run))?)
    }

    #[plugin_fn]
    pub fn collect_env_files(req: Json<Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::files(&WasmHost, &req.0))?)
    }
}

type Run<'a> = &'a dyn Fn(&[&str]) -> Result<ExecOutput, HostError>;

// ---------- processes ----------

/// processes asks ps three times: a column that may have spaces has to be the
/// last one.
fn processes(req: &Request, run: Run) -> ProcessPage {
    let mut errors = Vec::new();
    let mut ps = |args: &[&str]| {
        let failed = match run(args) {
            Ok(out) if out.exit_code == 0 && !out.stdout_truncated => return out.stdout,
            Ok(out) if out.stdout_truncated => "too much output".to_string(),
            Ok(out) => format!("exit code {}: {}", out.exit_code, out.stderr.trim()),
            Err(e) => e.message(),
        };
        errors.push(format!("ps {}: {failed}", args.join(" ")));
        String::new()
    };
    let list = ps(&["-A", "-o", "pid=,ppid=,uid=,gid=,user=,comm="]);
    let commands = ps(&["-A", "-ww", "-o", "pid=,command="]);
    // -E, not -e: that is -A here.
    let with_environment = ps(&["-A", "-E", "-ww", "-o", "pid=,command="]);
    let (commands, with_environment) = (by_pid(&commands), by_pid(&with_environment));
    let mut processes: Vec<_> = list.lines().filter_map(parse_process).collect();
    for p in &mut processes {
        let command = commands.get(&p.pid).copied();
        let words = command.unwrap_or_default().split_whitespace();
        p.cmdline = words.map(str::to_string).collect();
        p.executable = p.name.clone();
        // None when the process changed in between.
        let both = command.zip(with_environment.get(&p.pid));
        let rest = both.and_then(|(command, all)| all.strip_prefix(command));
        p.environment = parse_environment(rest.unwrap_or_default());
        if p.environment.is_empty() {
            p.environment_error = "ps shows none, as for programs that macOS protects".into();
        }
    }
    env::process_page(req, 0, processes, errors)
}

fn parse_process(line: &str) -> Option<Process> {
    let mut rest = line;
    let mut column = || {
        let (value, after) = rest.trim_start().split_once(' ')?;
        rest = after;
        Some(value)
    };
    let (pid, ppid) = (column()?.parse().ok()?, column()?.parse().ok()?);
    let (uid, gid) = (column()?.parse().ok()?, column()?.parse().ok()?);
    let user = column()?.to_string();
    Some(Process {
        pid,
        ppid,
        uid,
        gid,
        user,
        name: rest.trim().to_string(),
        ..Default::default()
    })
}

fn by_pid(output: &str) -> HashMap<u32, &str> {
    let lines = output
        .lines()
        .filter_map(|l| l.trim_start().split_once(' '));
    lines
        .filter_map(|(pid, command)| Some((pid.parse().ok()?, command.trim())))
        .collect()
}

/// parse_environment splits "A=1 B=2 3". ps does not mark where a value ends,
/// so what is not the start of a variable is taken as more of the last.
fn parse_environment(s: &str) -> Variables {
    let mut out: Vec<(String, String)> = Vec::new();
    for word in s.split(' ') {
        match word.split_once('=').filter(|(name, _)| is_name(name)) {
            Some((name, value)) => out.push((name.to_string(), value.to_string())),
            None => {
                if let Some((_, value)) = out.last_mut() {
                    value.push(' ');
                    value.push_str(word);
                }
            }
        }
    }
    let trimmed = out.into_iter().map(|(k, v)| (k, v.trim_end().to_string()));
    trimmed.collect()
}

fn is_name(s: &str) -> bool {
    let word = |c: char| c.is_ascii_alphanumeric() || c == '_';
    s.starts_with(|c: char| word(c) && !c.is_ascii_digit()) && s.chars().all(word)
}

// ---------- files ----------

const SYSTEM_STARTUP: &[&str] = &[
    "/etc/profile",
    "/etc/bashrc",
    "/etc/bashrc_Apple_Terminal",
    "/etc/zshenv",
    "/etc/zprofile",
    "/etc/zshrc",
    "/etc/zlogin",
    "/etc/csh.cshrc",
    "/etc/csh.login",
];
const HOME_STARTUP: &[&str] = &[
    ".profile",
    ".bash_profile",
    ".bash_login",
    ".bashrc",
    ".zshenv",
    ".zprofile",
    ".zshrc",
    ".zlogin",
    ".cshrc",
    ".tcshrc",
];

fn files(host: &dyn Host, req: &Request) -> FilePage {
    let (targets, error) = targets(host);
    env::file_page(req, &targets, error.as_slice(), |t| {
        env::parse_file(host, &t.path, |data| match t.kind {
            "launchd" => parse_plist(data),
            "paths" => Ok(parse_paths(&decode(data))),
            _ => Ok(decode(data).lines().filter_map(parse_assignment).collect()),
        })
    })
}

/// targets are the files that may set variables, and why /Users could not be
/// listed.
fn targets(host: &dyn Host) -> (Vec<Target>, Option<String>) {
    let in_dir = |dir: &str, ending: &str| -> Vec<String> {
        let (entries, _) = host.list(dir, MAX_PLISTS).unwrap_or_default();
        let wanted = entries
            .into_iter()
            .filter(|e| !e.stat.is_dir && !e.name.starts_with('.') && e.name.ends_with(ending));
        wanted.map(|e| format!("{dir}/{}", e.name)).collect()
    };
    let mut out = vec![Target::of_system("/etc/paths", "paths")];
    let mut system = |paths: Vec<String>, kind| {
        out.extend(paths.iter().map(|p| Target::of_system(p, kind)));
    };
    system(in_dir("/etc/paths.d", ""), "paths");
    system(
        SYSTEM_STARTUP.iter().map(|p| p.to_string()).collect(),
        "shell",
    );
    system(in_dir("/Library/LaunchDaemons", ".plist"), "launchd");
    system(in_dir("/Library/LaunchAgents", ".plist"), "launchd");

    let mut add_home = |home: &str, user: &str| {
        let startup = HOME_STARTUP
            .iter()
            .map(|f| (format!("{home}/{f}"), "shell"));
        let agents = in_dir(&format!("{home}/Library/LaunchAgents"), ".plist");
        let agents = agents.into_iter().map(|p| (p, "launchd"));
        out.extend(startup.chain(agents).map(|(path, kind)| Target {
            path,
            kind,
            user: user.to_string(),
            home: home.to_string(),
        }));
    };
    add_home("/var/root", "root");
    let (homes, error) = homes(host, "/Users", "/");
    homes.iter().for_each(|h| add_home(&h.path, &h.user));
    (out, error)
}

/// parse_assignment reads "NAME=value" and "export NAME=value".
fn parse_assignment(line: &str) -> Option<(String, String)> {
    let line = line.trim();
    let export = ["export ", "declare -x ", "typeset -x "];
    let rest = export.iter().find_map(|p| line.strip_prefix(p));
    let (name, value) = rest.unwrap_or(line).split_once('=')?;
    let name = name.trim();
    is_name(name).then(|| (name.to_string(), unquote(value).to_string()))
}

/// parse_paths joins the directories of a file like /etc/paths, one per line.
fn parse_paths(content: &str) -> Variables {
    let lines = content.lines().map(str::trim);
    let dirs: Vec<_> = lines
        .filter(|l| !l.is_empty() && !l.starts_with('#'))
        .collect();
    match dirs.is_empty() {
        true => Variables::new(),
        false => [("PATH".to_string(), dirs.join(":"))].into(),
    }
}

/// parse_plist reads the EnvironmentVariables of a launchd job. The binary
/// format is not read, but whether it has that key can be seen.
fn parse_plist(data: &[u8]) -> Result<Variables, HostError> {
    const KEY: &str = "EnvironmentVariables";
    if data.starts_with(b"bplist") {
        return match data.windows(KEY.len()).any(|w| w == KEY.as_bytes()) {
            true => Err(HostError::Other(format!(
                "has {KEY}, but is a binary property list, not read"
            ))),
            false => Ok(Variables::new()),
        };
    }
    let text = decode(data);
    let dict = || {
        let (_, rest) = text.split_once(&format!("<key>{KEY}</key>"))?;
        let rest = rest.trim_start().strip_prefix("<dict>")?;
        Some(rest.split_once("</dict>")?.0)
    };
    let mut out = Variables::new();
    let mut key = None;
    for element in dict().unwrap_or_default().split('<') {
        match element.split_once('>') {
            Some(("key", text)) => key = Some(unescape_xml(text.trim())),
            Some(("string", text)) => out.extend(key.take().map(|k| (k, unescape_xml(text)))),
            _ => {}
        }
    }
    Ok(out)
}

fn unescape_xml(s: &str) -> String {
    s.replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"")
        .replace("&apos;", "'")
        .replace("&amp;", "&")
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};

    const MANIFEST: &str = include_str!("../plugin.yaml");

    fn vars(pairs: &[(&str, &str)]) -> Variables {
        pairs
            .iter()
            .map(|(k, v)| (k.to_string(), v.to_string()))
            .collect()
    }

    /// Answers like ps of macOS, by the manual page.
    fn ps(args: &[&str]) -> Result<ExecOutput, HostError> {
        let stdout = match args.join(" ").as_str() {
            "-A -o pid=,ppid=,uid=,gid=,user=,comm=" => {
                "    1     0     0     0 root  /sbin/launchd\n  501     1    -2    -2 nobody /Applications/A B.app/A B\n  777     1   501    20 ann  -zsh\n"
            }
            "-A -ww -o pid=,command=" => {
                "    1 /sbin/launchd\n  501 /Applications/A B.app/A B --x=1 y\n  777 -zsh\n"
            }
            "-A -E -ww -o pid=,command=" => {
                "    1 /sbin/launchd\n  501 /Applications/A B.app/A B --x=1 y PATH=/usr/bin:/bin MSG=hello  big world T=a=b= EMPTY=\n  777 other A=1\n"
            }
            other => panic!("ps {other}"),
        };
        Ok(ExecOutput {
            stdout: stdout.into(),
            ..Default::default()
        })
    }

    #[test]
    fn processes_with_their_environment() {
        let page = processes(&Request::default(), &ps);
        assert_eq!(
            (page.processes.len(), page.done, page.errors.len()),
            (3, true, 0)
        );
        let [launchd, app, changed] = &page.processes[..] else {
            panic!()
        };
        assert!(launchd.environment.is_empty() && !launchd.environment_error.is_empty());
        assert_eq!(
            (app.uid, app.user.as_str(), app.name.as_str()),
            (-2, "nobody", "/Applications/A B.app/A B")
        );
        assert_eq!(app.cmdline.last().unwrap(), "y");
        let want = [
            ("PATH", "/usr/bin:/bin"),
            ("MSG", "hello  big world"),
            ("T", "a=b="),
            ("EMPTY", ""),
        ];
        assert_eq!(app.environment, vars(&want));
        assert_eq!(app.environment_error, "");
        // Its arguments could be taken for variables otherwise.
        assert!(changed.environment.is_empty());
    }

    #[test]
    fn says_that_ps_failed() {
        let page = processes(&Request::default(), &|_| Err(HostError::PermissionDenied));
        assert!(page.done && page.processes.is_empty());
        assert_eq!(
            page.errors[2],
            "ps -A -E -ww -o pid=,command=: permission denied"
        );
    }

    #[test]
    fn files_that_set_variables() {
        let plist = "<plist><dict><key>Label</key><string>x</string>\n<key>EnvironmentVariables</key>\n<dict>\n<key>A</key>\n<string>x &amp; y</string></dict><key>B</key><string>no</string></dict></plist>";
        let binary = "bplist00..EnvironmentVariables..";
        let host = FakeHost::new(|p| allowed(MANIFEST, p))
            .file("/etc/paths", "/usr/local/bin\n/usr/bin\n\n")
            .file("/etc/zshrc", "# no=1\nexport LANG=\"C\"\nif x; then\n")
            .file("/etc/paths.d/go", "/usr/local/go/bin\n")
            .file("/Library/LaunchDaemons/a.plist", plist)
            .file("/Library/LaunchDaemons/b.plist", binary)
            .file("/Library/LaunchDaemons/c.plist", "bplist00")
            .file("/Users/ann/.zshenv", "TOKEN=1")
            .error("/Users/bob/.zshrc", HostError::PermissionDenied)
            .file("/Users/bob/x", "")
            .file("/Users/ann/Library/LaunchAgents/d.plist", plist);
        for t in targets(&host).0 {
            assert!(allowed(MANIFEST, &t.path), "{}", t.path);
        }
        let page = files(&host, &Request::default());
        let got: Vec<_> = page
            .files
            .iter()
            .map(|f| {
                (
                    f.path.as_str(),
                    f.kind,
                    f.user.as_str(),
                    f.variables.clone(),
                )
            })
            .collect();
        let want = [
            (
                "/etc/paths",
                "paths",
                "",
                vars(&[("PATH", "/usr/local/bin:/usr/bin")]),
            ),
            (
                "/etc/paths.d/go",
                "paths",
                "",
                vars(&[("PATH", "/usr/local/go/bin")]),
            ),
            ("/etc/zshrc", "shell", "", vars(&[("LANG", "C")])),
            (
                "/Library/LaunchDaemons/a.plist",
                "launchd",
                "",
                vars(&[("A", "x & y")]),
            ),
            (
                "/Users/ann/.zshenv",
                "shell",
                "ann",
                vars(&[("TOKEN", "1")]),
            ),
            (
                "/Users/ann/Library/LaunchAgents/d.plist",
                "launchd",
                "ann",
                vars(&[("A", "x & y")]),
            ),
        ];
        assert_eq!(got, want);
        let notes = [
            "/Library/LaunchDaemons/b.plist: has EnvironmentVariables, but is a binary property list, not read",
            "/Users/bob (user bob): permission denied, environment not collected",
        ];
        assert_eq!(page.errors, notes);
        assert!(page.done);
    }
}
