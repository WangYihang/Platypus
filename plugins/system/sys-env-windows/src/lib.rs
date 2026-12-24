//! sys-env-windows: sys-env-linux for Windows. The variables of the machine and
//! of the users are in the registry, which one fixed PowerShell script
//! reads. Of the processes only the agent's own environment can be had.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::env::{self, unquote, FilePage, Process, ProcessPage, Request, Target, Variables};
use collector::homes::homes;
use collector::host::{ExecOutput, Host, HostError};
use collector::text::decode;
use serde::Deserialize;

const POWERSHELL: &str = "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe";
const SCRIPT: &str = include_str!("probe.ps1");
const ENVIRONMENT: &str =
    "$environment = [Environment]::GetEnvironmentVariables('Process')\n";
const MACHINE: &str =
    "registry:HKLM\\SYSTEM\\CurrentControlSet\\Control\\Session Manager\\Environment";

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use collector::env::Request;
    use collector::wasm::{exec, WasmHost};
    use extism_pdk::*;

    fn run() -> Result<collector::host::ExecOutput, collector::host::HostError> {
        // The path of the modules is set after the environment was read.
        let script = format!("{}{}{}", crate::ENVIRONMENT, powershell::MODULES, crate::SCRIPT);
        let args = ["-NoProfile", "-NonInteractive", "-Command", &script];
        // With the agent's environment, which the script reports.
        exec(
            crate::POWERSHELL,
            &args.map(String::from),
            &[],
            25_000,
            8 << 20,
        )
    }

    #[plugin_fn]
    pub fn collect_env(req: Json<Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::processes(&req.0, &run))?)
    }

    #[plugin_fn]
    pub fn collect_env_files(req: Json<Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::files(
            &WasmHost, &req.0, &run,
        ))?)
    }
}

type Run<'a> = &'a dyn Fn() -> Result<ExecOutput, HostError>;

/// Probe is what the script prints.
#[derive(Deserialize)]
struct Probe {
    /// The agent's, 0 when it was not found.
    pid: u32,
    name: Option<String>,
    path: Option<String>,
    process: Option<Variables>,
    machine: Option<Variables>,
    users: Vec<UserScope>,
}

/// UserScope is the variables of an account that is logged in or runs a
/// service: the registry only has those.
#[derive(Deserialize)]
struct UserScope {
    sid: String,
    name: Option<String>,
    variables: Option<Variables>,
}

fn probe(run: Run) -> Result<Probe, String> {
    let failed = |why: String| format!("PowerShell, for the registry: {why}");
    let out = run().map_err(|e| failed(e.message()))?;
    serde_json::from_str(out.stdout.trim_start_matches('\u{feff}')).map_err(|_| {
        let stderr = out.stderr.lines().next().unwrap_or_default();
        failed(
            format!("exit code {}, no answer {stderr}", out.exit_code)
                .trim_end()
                .into(),
        )
    })
}

fn processes(req: &Request, run: Run) -> ProcessPage {
    // The one process was on the first page.
    if req.after_pid > 0 {
        return env::process_page(req, 0, vec![], vec![]);
    }
    let probe = match probe(run) {
        Ok(p) if p.pid > 0 => p,
        Ok(_) => {
            return env::process_page(
                req,
                0,
                vec![],
                vec!["the agent's process was not found".into()],
            )
        }
        Err(e) => return env::process_page(req, 0, vec![], vec![e]),
    };
    let agent = Process {
        pid: probe.pid,
        name: probe.name.unwrap_or_default(),
        executable: probe.path.unwrap_or_default(),
        environment: probe.process.unwrap_or_default(),
        ..Default::default()
    };
    env::process_page(req, probe.pid, vec![agent], vec![])
}

// ---------- registry and profiles ----------

const SYSTEM_PROFILES: &[&str] = &[
    "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\profile.ps1",
    "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\Microsoft.PowerShell_profile.ps1",
];
/// In the documents of a user.
const USER_PROFILES: &[&str] = &[
    "WindowsPowerShell\\profile.ps1",
    "WindowsPowerShell\\Microsoft.PowerShell_profile.ps1",
    "PowerShell\\profile.ps1",
    "PowerShell\\Microsoft.PowerShell_profile.ps1",
];

fn files(host: &dyn Host, req: &Request, run: Run) -> FilePage {
    let (mut targets, mut registry, mut errors) = (vec![], vec![], vec![]);
    match probe(run) {
        Ok(p) => {
            targets.push(Target::of_system(MACHINE, "system"));
            registry.push(p.machine.unwrap_or_default());
            for u in p.users {
                let name = u.name.unwrap_or_default();
                targets.push(Target {
                    path: format!("registry:HKU\\{}\\Environment", u.sid),
                    kind: "user",
                    // Without the domain, like the name of a profile.
                    user: name.rsplit('\\').next().unwrap_or_default().to_string(),
                    home: String::new(),
                });
                registry.push(u.variables.unwrap_or_default());
            }
        }
        Err(e) => errors.push(e),
    }
    errors.extend(add_profiles(host, &mut targets));
    // The registry's come first.
    let in_registry = targets.iter().zip(&registry);
    env::file_page(req, &targets, &errors, |t| {
        match in_registry.clone().find(|(r, _)| r.path == t.path) {
            Some((_, variables)) => Ok(variables.clone()),
            None => env::parse_file(host, &t.path, |data| {
                Ok(decode(data).lines().filter_map(parse_assignment).collect())
            }),
        }
    })
}

/// add_profiles adds the PowerShell profiles, and returns why C:\Users could
/// not be listed.
fn add_profiles(host: &dyn Host, targets: &mut Vec<Target>) -> Option<String> {
    targets.extend(
        SYSTEM_PROFILES
            .iter()
            .map(|p| Target::of_system(p, "shell")),
    );
    let (homes, error) = homes(host, "C:\\Users", "\\");
    for h in homes {
        let mut documents = vec![format!("{}\\Documents", h.path)];
        // OneDrive moves the documents, and may be called "OneDrive - Firm".
        let (entries, _) = host.list(&h.path, 1000).unwrap_or_default();
        let clouds = entries.iter().filter(|e| e.name.starts_with("OneDrive"));
        documents.extend(clouds.map(|e| format!("{}\\{}\\Documents", h.path, e.name)));
        for (dir, profile) in documents
            .iter()
            .flat_map(|d| USER_PROFILES.iter().map(move |p| (d, p)))
        {
            targets.push(Target {
                path: format!("{dir}\\{profile}"),
                kind: "shell",
                user: h.user.clone(),
                home: h.path.clone(),
            });
        }
    }
    error
}

/// parse_assignment reads the two ways a profile sets a variable to a text:
/// $env:NAME = 'value' and [Environment]::SetEnvironmentVariable('NAME',
/// 'value'). One with a $ in it is an expression, which is left out.
fn parse_assignment(line: &str) -> Option<(String, String)> {
    const PREFIX: &str = "$env:";
    const CALL: &str = "setenvironmentvariable(";
    let line = line.trim();
    if line.starts_with('#') {
        return None;
    }
    let lower = line.to_ascii_lowercase();
    let (name, value) = if lower.starts_with(PREFIX) {
        line[PREFIX.len()..].split_once('=')?
    } else {
        let arguments = &line[lower.find(CALL)? + CALL.len()..];
        let (name, rest) = arguments.split_once(')')?.0.split_once(',')?;
        (name, rest.split(',').next()?)
    };
    let (name, value) = (unquote(name), unquote(value));
    (is_name(name) && !value.contains('$')).then(|| (name.to_string(), value.to_string()))
}

/// is_name: Windows has names such as ProgramFiles(x86).
fn is_name(s: &str) -> bool {
    let start = |c: char| c.is_ascii_alphabetic() || c == '_';
    s.starts_with(start)
        && s.chars()
            .all(|c| start(c) || c.is_ascii_digit() || "().".contains(c))
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};

    const MANIFEST: &str = include_str!("../plugin.yaml");
    const ANSWER: &str = r#"{"pid":4242,"name":"platypus-agent","path":"C:\\a.exe","process":{"FOO":"a=b"},"machine":{"Path":"C:\\Windows"},"users":[{"sid":"S-1-5-18","name":"NT AUTHORITY\\SYSTEM","variables":{"TEMP":"T"}},{"sid":"S-1-5-21-1","name":null,"variables":null}]}"#;

    fn answer(stdout: &str) -> impl Fn() -> Result<ExecOutput, HostError> + '_ {
        move || {
            Ok(ExecOutput {
                stdout: stdout.into(),
                stderr: "blocked\nx".into(),
                ..Default::default()
            })
        }
    }

    fn vars(k: &str, v: &str) -> Variables {
        [(k.to_string(), v.to_string())].into()
    }

    #[test]
    fn the_agent_is_the_process() {
        let mut req = Request::default();
        let page = processes(&req, &answer(ANSWER));
        assert_eq!(
            (page.agent_pid, page.next_after_pid, page.done),
            (4242, 4242, true)
        );
        assert_eq!(page.processes[0].environment, vars("FOO", "a=b"));
        assert_eq!(page.processes[0].name, "platypus-agent");
        req.after_pid = 4242;
        assert!(processes(&req, &|| panic!()).processes.is_empty());
    }

    #[test]
    fn says_that_powershell_failed() {
        let want = "PowerShell, for the registry: exit code 0, no answer blocked";
        assert_eq!(processes(&Request::default(), &answer("")).errors, [want]);
        let host = FakeHost::new(|_| true);
        let page = files(&host, &Request::default(), &|| {
            Err(HostError::Other("exec: x".into()))
        });
        assert_eq!(
            page.errors,
            [
                "PowerShell, for the registry: exec: x",
                "C:\\Users: no such file"
            ]
        );
        assert!(page.done);
    }

    #[test]
    fn registry_and_profiles() {
        let utf16: Vec<u8> = "\u{feff}$env:LANG = 'é'\r\n"
            .encode_utf16()
            .flat_map(u16::to_le_bytes)
            .collect();
        let cloud = "C:\\Users\\ann\\OneDrive - Firm\\Documents\\PowerShell\\profile.ps1";
        let old = "C:\\Users\\ann\\Documents\\WindowsPowerShell\\profile.ps1";
        let host = FakeHost::new(|p| allowed(MANIFEST, p))
            .bytes(old, &utf16)
            .file(cloud, "$Env:A=\"1\"\n")
            .file(
                "C:\\Users\\Public\\Documents\\PowerShell\\profile.ps1",
                "$env:A=1",
            );
        let mut targets = vec![];
        add_profiles(&host, &mut targets);
        for t in targets {
            assert!(allowed(MANIFEST, &t.path), "{}", t.path);
        }
        let page = files(&host, &Request::default(), &answer(ANSWER));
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
            (MACHINE, "system", "", vars("Path", "C:\\Windows")),
            (
                "registry:HKU\\S-1-5-18\\Environment",
                "user",
                "SYSTEM",
                vars("TEMP", "T"),
            ),
            (old, "shell", "ann", vars("LANG", "é")),
            (cloud, "shell", "ann", vars("A", "1")),
        ];
        assert_eq!(got, want);
        assert_eq!(page.errors, [""; 0]);
    }

    #[test]
    fn assignments_of_profiles() {
        let parse = |l| parse_assignment(l).map(|(k, v)| format!("{k}={v}"));
        assert_eq!(
            parse("$Env:ProgramFiles(x86)=\"q\""),
            Some("ProgramFiles(x86)=q".into())
        );
        assert_eq!(
            parse("[Environment]::SetEnvironmentVariable('E','v','User')"),
            Some("E=v".into())
        );
        for not in [
            "$env:D = \"$HOME/bin\"",
            "# $env:A=1",
            "Write-Host hi",
            "日本語",
            "$env:",
            "[Environment]::SetEnvironmentVariable('P',",
        ] {
            assert_eq!(parse(not), None, "{not}");
        }
    }
}
