//! One PowerShell script that prints one JSON object: how the plugins for
//! Windows learn what is in no file. Starting PowerShell takes longer than most
//! scripts, so a plugin puts all its questions into one.

use collector::host::{ExecOutput, HostError};
use collector::text::clean;
use serde::de::DeserializeOwned;

/// First in every script. An agent that was started from PowerShell 7 hands on
/// its modules, which do not load here. Get-Package is below Program Files.
pub const MODULES: &str = "$env:PSModulePath = \"$PSHOME\\Modules;$([Environment]::GetFolderPath('ProgramFiles'))\\WindowsPowerShell\\Modules\"\n";

/// literal is s as a string of PowerShell, which takes typographic quotes for
/// plain ones and expands nothing between single quotes.
pub fn literal(s: &str) -> String {
    let mut out = String::from("'");
    for c in s.chars() {
        if matches!(c, '\'' | '\u{2018}'..='\u{201b}') {
            out.push(c);
        }
        out.push(c);
    }
    out + "'"
}

/// What the scripts for run start with: it fills $out and wraps in Try-To what may
/// fail, so that one part that cannot be read does not cost the others.
#[cfg(target_arch = "wasm32")]
const PRELUDE: &str = include_str!("prelude.ps1");

/// explain says in words what the usual errors of Try-To mean. The words of
/// Windows itself are in its own language.
pub fn explain(code: &str) -> String {
    match code {
        "0x80070422" => "the Windows Update service is turned off".into(),
        "0x80070005" | "0x8013150A" => "access is denied".into(),
        "0x80004002" => "a value has an unexpected type".into(),
        code => format!("Windows answered with the error {}", clean(code, 20)),
    }
}

/// run starts a script of the plugin's own, never one with a value in it.
#[cfg(target_arch = "wasm32")]
pub fn run(script: &str, timeout_ms: u32) -> Result<ExecOutput, HostError> {
    const PROGRAM: &str = "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe";
    let script =
        format!("{MODULES}{PRELUDE}{script}ConvertTo-Json -Compress -Depth 5 -InputObject $out");
    let args = ["-NoProfile", "-NonInteractive", "-Command", &script];
    collector::wasm::exec(PROGRAM, &args.map(String::from), &[], timeout_ms, 8 << 20)
}

/// answer decodes the last whole object that the script printed, or says why
/// there is none. A script prints one before a slow part, which may not end.
pub fn answer<T: DeserializeOwned>(ran: Result<ExecOutput, HostError>) -> Result<T, String> {
    let out = ran.map_err(|e| format!("PowerShell: {}", e.message()))?;
    let mut lines = out.stdout.trim_start_matches('\u{feff}').lines().rev();
    let last = lines.find_map(|line| serde_json::from_str(line.trim()).ok());
    // A program killed on Windows exits with 1, so the agent says why.
    let killed = out.exit_code == -1 || out.stderr.contains("timed out after");
    last.ok_or_else(|| match out.exit_code {
        _ if killed => "PowerShell took too long".into(),
        code => format!("PowerShell gave no answer (exit code {code})"),
    })
}

/// A list that ConvertTo-Json may have written as null or, with one entry, as
/// that entry.
pub fn list<'de, D, T>(d: D) -> Result<Vec<T>, D::Error>
where
    D: serde::Deserializer<'de>,
    T: serde::Deserialize<'de>,
{
    #[derive(serde::Deserialize)]
    #[serde(untagged)]
    enum Any<T> {
        Many(Vec<T>),
        One(T),
        None,
    }
    Ok(match serde::Deserialize::deserialize(d)? {
        Any::Many(v) => v,
        Any::One(v) => vec![v],
        Any::None => vec![],
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn printed(stdout: &str, exit_code: i32) -> Result<Vec<u32>, String> {
        answer(Ok(ExecOutput {
            stdout: stdout.into(),
            exit_code,
            ..Default::default()
        }))
    }

    #[test]
    fn answers() {
        assert_eq!(printed("\u{feff}[1,2]\r\n", 0), Ok(vec![1, 2]));
        // Cut off after the first of two.
        assert_eq!(printed("[1]\r\n[2,", -1), Ok(vec![1]));
        assert_eq!(printed("", -1), Err("PowerShell took too long".into()));
        assert_eq!(
            printed("[1,", 1),
            Err("PowerShell gave no answer (exit code 1)".into())
        );
        let killed = answer::<u32>(Ok(ExecOutput {
            stderr: "timed out after 80000 ms".into(),
            exit_code: 1,
            ..Default::default()
        }));
        assert_eq!(killed, Err("PowerShell took too long".into()));
        let refused = answer::<u32>(Err(HostError::OutOfScope)).unwrap_err();
        assert!(refused.starts_with("PowerShell: "), "{refused}");
    }

    #[test]
    fn literals() {
        assert_eq!(literal("MSSQL$X"), "'MSSQL$X'");
        assert_eq!(literal("a'b\u{2019}c"), "'a''b\u{2019}\u{2019}c'");
    }

    #[test]
    fn errors_in_words() {
        assert_eq!(explain("0x80070005"), "access is denied");
        assert!(explain("0x8024402C").contains("0x8024402C"));
    }

    #[test]
    fn lists() {
        #[derive(serde::Deserialize)]
        struct L(#[serde(deserialize_with = "list")] Vec<u32>);
        let read = |s: &str| serde_json::from_str::<L>(s).unwrap().0;
        assert_eq!(read("[1,2]"), [1, 2]);
        assert_eq!(read("1"), [1]);
        assert!(read("null").is_empty());
    }
}
