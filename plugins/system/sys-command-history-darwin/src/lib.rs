//! sys-command-history-darwin: sys-command-history-linux for macOS.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::history::{self, powershell_file, Files, Reading, Request, Response};
use collector::homes::homes;
use collector::host::Host;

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

/// files are the ones of root and of every home in /Users, and why /Users
/// could not be listed.
fn files(host: &dyn Host) -> (Files, Option<String>) {
    let mut files = Files::default();
    let mut add = |home: &str, user: &str| {
        files.add_home(host, home, user);
        let dir = format!("{home}/.local/share/powershell/PSReadLine");
        files.add_matching(host, home, user, &dir, "/", powershell_file);
    };
    add("/var/root", "root");
    let (homes, error) = homes(host, "/Users", "/");
    homes.iter().for_each(|h| add(&h.path, &h.user));
    (files, error)
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};
    use collector::host::HostError;

    const MANIFEST: &str = include_str!("../plugin.yaml");

    fn host() -> FakeHost {
        FakeHost::new(|p| allowed(MANIFEST, p))
    }

    #[test]
    fn collects_every_shell_of_every_home() {
        let host = host()
            .file(
                "/Users/ann/.zsh_history",
                ": 1700000000:0;for i in 1; do\\\necho\\\ndone\n",
            )
            .file("/Users/ann/.zsh_sessions/A.history", "ls\n")
            .file(
                "/Users/ann/.sqlite_history",
                "_HiStOrY_V2_\nselect\\0401;\n",
            )
            .file(
                "/Users/bob/.local/share/powershell/PSReadLine/ConsoleHost_history.txt",
                "a {`\n}\n",
            )
            .file("/Users/Shared/.bash_history", "no\n")
            .file("/var/root/.sh_history", "id\n");
        for f in files(&host).0.iter() {
            assert!(allowed(MANIFEST, &f.path), "{}", f.path);
        }
        let page = collect(&host, &Request::default());
        let got: Vec<_> = page
            .entries
            .iter()
            .map(|e| (e.user.as_str(), e.shell.as_str(), e.command.as_str()))
            .collect();
        let want = [
            ("ann", "sqlite", "select 1;"),
            ("ann", "zsh", "for i in 1; do\necho\ndone"),
            ("ann", "zsh", "ls"),
            ("bob", "powershell", "a {\n}"),
            ("root", "sh", "id"),
        ];
        assert_eq!(got, want);
        assert_eq!(page.errors, [""; 0]);
    }

    #[test]
    fn says_what_was_not_read() {
        let host = host()
            .error("/Users", HostError::PermissionDenied)
            .error("/var/root/.zsh_history", HostError::PermissionDenied);
        let want = [
            "/Users: permission denied",
            "/var/root (user root): permission denied, history not collected",
        ];
        assert_eq!(collect(&host, &Request::default()).errors, want);
    }
}
