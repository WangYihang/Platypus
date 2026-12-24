//! sys-command-history-windows: sys-command-history-linux for Windows, where
//! PowerShell is what keeps a history: PSReadLine, one file per program
//! with a prompt. cmd.exe keeps none.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::history::{self, powershell_file, Files, Reading, Request, Response};
use collector::homes::homes;
use collector::host::Host;

const PSREADLINE: &str = "AppData\\Roaming\\Microsoft\\Windows\\PowerShell\\PSReadLine";
/// What services run as has its profile elsewhere.
const SYSTEM_HOMES: &[(&str, &str)] = &[
    ("C:\\Windows\\System32\\config\\systemprofile", "SYSTEM"),
    (
        "C:\\Windows\\ServiceProfiles\\LocalService",
        "LOCAL SERVICE",
    ),
    (
        "C:\\Windows\\ServiceProfiles\\NetworkService",
        "NETWORK SERVICE",
    ),
];

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use collector::history::Request;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_history(req: Json<Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::collect(&WasmHost, &req.0))?)
    }
}

fn collect(host: &dyn Host, req: &Request) -> Response {
    let (files, error) = files(host);
    history::collect(host, req, &files, error.as_slice(), Reading::Typed)
}

/// files are those of PSReadLine in every profile, and why C:\Users could not
/// be listed.
fn files(host: &dyn Host) -> (Files, Option<String>) {
    let mut files = Files::default();
    let mut add = |home: &str, user: &str| {
        let dir = format!("{home}\\{PSREADLINE}");
        // By name too: that a profile may not be read shows there.
        let usual = format!("{dir}\\ConsoleHost_history.txt");
        files.add(home, user, usual, "powershell");
        files.add_matching(host, home, user, &dir, "\\", powershell_file);
    };
    let (homes, error) = homes(host, "C:\\Users", "\\");
    homes.iter().for_each(|h| add(&h.path, &h.user));
    SYSTEM_HOMES.iter().for_each(|(home, user)| add(home, user));
    (files, error)
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};
    use collector::host::HostError;

    const MANIFEST: &str = include_str!("../plugin.yaml");

    fn file(home: &str, name: &str) -> String {
        format!("{home}\\{PSREADLINE}\\{name}_history.txt")
    }

    #[test]
    fn collects_every_prompt_of_every_profile() {
        let code = file("C:\\Users\\ann", "Visual Studio Code Host");
        let host = FakeHost::new(|p| allowed(MANIFEST, p))
            .file(
                &file("C:\\Users\\ann", "ConsoleHost"),
                "dir\r\na {`\r\n}\r\n",
            )
            .file(&code, "code\r\n")
            .file(
                "C:\\Users\\ann\\Documents\\PowerShell\\profile.ps1",
                "no\r\n",
            )
            .error(
                &file("C:\\Users\\bob", "ConsoleHost"),
                HostError::PermissionDenied,
            )
            .file("C:\\Users\\bob\\x", "x")
            .file(&file(SYSTEM_HOMES[0].0, "ConsoleHost"), "whoami\r\n");
        for f in files(&host).0.iter() {
            assert!(allowed(MANIFEST, &f.path), "{}", f.path);
        }
        let page = collect(&host, &Request::default());
        let got: Vec<_> = page
            .entries
            .iter()
            .map(|e| (e.user.as_str(), e.line_no, e.command.as_str()))
            .collect();
        let want = [
            ("ann", 1, "dir"),
            ("ann", 2, "a {\n}"),
            ("ann", 1, "code"),
            ("SYSTEM", 1, "whoami"),
        ];
        assert_eq!(got, want);
        assert_eq!(page.entries[2].source_path, code);
        assert_eq!(page.entries[0].shell, "powershell");
        let note = "C:\\Users\\bob (user bob): permission denied, history not collected";
        assert_eq!(page.errors, [note]);
    }
}
