//! sys-pkg-audit-windows: which updates Windows knows to be missing, how old
//! that answer is, whether it updates by itself and whether it waits for a
//! restart, for the server's inventory.
//!
//! One PowerShell script asks for all of it. It searches with Online = false,
//! and only where Windows has searched before: so Windows answers from what it
//! found and asks no server.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::host::{ExecOutput, HostError};
use collector::text::{clean, Warning};
use powershell::{answer, explain, list};
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_package_audit(_: ()) -> FnResult<String> {
        let ran = powershell::run(include_str!("probe.ps1"), 80_000);
        Ok(serde_json::to_string(&crate::page(ran))?)
    }
}

const MANAGER: &str = "windows";
const SECURITY_UPDATES: &str = "0fa1201d-4330-4fa8-8ae9-b877473b6441";
/// Of the antivirus. They come several times a day.
const DEFINITION_UPDATES: &str = "e0789628-ce08-4437-be74-2495b842f43b";
const MAX_UPDATES: usize = 1000;
const MAX_FIELD: usize = 300;

/// What the script prints. What is absent could not be read, or is not set.
#[derive(Deserialize, Default)]
#[serde(default)]
struct Probe {
    /// By what was asked, with the HRESULT.
    errors: BTreeMap<String, String>,
    build: String,
    #[serde(deserialize_with = "maybe_list")]
    reboot: Option<Vec<String>>,
    service_start: Option<i64>,
    no_auto_update: Option<i64>,
    au_options: Option<i64>,
    wsus: Option<String>,
    level: Option<i64>,
    searched_unix: Option<i64>,
    installed_unix: Option<i64>,
    result: Option<i64>,
    /// Whether Windows still has results of a search.
    cached: bool,
    #[serde(deserialize_with = "list")]
    updates: Vec<Found>,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct Found {
    title: Option<String>,
    severity: Option<String>,
    #[serde(deserialize_with = "list")]
    kb: Vec<String>,
    #[serde(deserialize_with = "list")]
    categories: Vec<String>,
}

fn maybe_list<'de, D: serde::Deserializer<'de>>(d: D) -> Result<Option<Vec<String>>, D::Error> {
    list(d).map(Some)
}

#[derive(Serialize)]
struct Page {
    items: Vec<Item>,
    done: bool,
}

#[derive(Serialize, Debug, PartialEq)]
#[serde(tag = "item", rename_all = "snake_case")]
enum Item {
    Pending(Pending),
    Lists {
        manager: &'static str,
        refreshed_unix: i64,
    },
    Automatic {
        name: &'static str,
        value: String,
    },
    Restart {
        required: bool,
        /// Without this, that no restart is required says nothing.
        reliable: bool,
        running: String,
    },
    Warning(Warning),
}

/// Pending is the answer of sys-pkg-linux to pending_updates.
#[derive(Serialize, Debug, Default, PartialEq)]
struct Pending {
    manager: &'static str,
    #[serde(skip_serializing_if = "String::is_empty")]
    unknown: String,
    updates: Vec<Update>,
    updates_total: usize,
    security_total: usize,
    #[serde(skip_serializing_if = "Option::is_none")]
    installed_unix: Option<i64>,
}

#[derive(Serialize, Debug, PartialEq)]
struct Update {
    /// The title, in the language of the host.
    name: String,
    repository: String,
    security: &'static str,
    severity: String,
    advisory: String,
}

fn page(ran: Result<ExecOutput, HostError>) -> Page {
    let items = match answer::<Probe>(ran) {
        Ok(probe) => probe.items(),
        Err(unknown) => vec![Item::Pending(Pending {
            manager: MANAGER,
            unknown,
            ..Default::default()
        })],
    };
    Page { items, done: true }
}

impl Probe {
    fn items(self) -> Vec<Item> {
        let mut items = Vec::new();
        for what in ["reboot", "settings", "automatic"] {
            if let Some(code) = self.errors.get(what) {
                let message = format!("could not be read: {}", explain(code));
                items.push(Item::Warning(Warning::new("error", what, 0, &message)));
            }
        }
        items.push(Item::Restart {
            required: self.reboot.as_ref().is_some_and(|keys| !keys.is_empty()),
            reliable: self.reboot.is_some(),
            running: format!("Windows {}", clean(&self.build, 40)),
        });
        items.extend(self.settings());
        if let Some(refreshed_unix) = self.searched_unix.filter(|t| *t > 0) {
            items.push(Item::Lists {
                manager: MANAGER,
                refreshed_unix,
            });
        }
        items.push(Item::Pending(self.pending()));
        items
    }

    fn settings(&self) -> Vec<Item> {
        let numbers = [
            ("NotificationLevel", self.level),
            ("NoAutoUpdate", self.no_auto_update),
            ("AUOptions", self.au_options),
            ("wuauserv.Start", self.service_start),
        ];
        let set = numbers
            .into_iter()
            .filter_map(|(name, v)| Some((name, v?.to_string())));
        let wsus = self.server().map(|host| ("WUServer", host));
        set.chain(wsus)
            .map(|(name, value)| Item::Automatic { name, value })
            .collect()
    }

    /// The host of the WSUS server that says what is missing, if there is one.
    fn server(&self) -> Option<String> {
        let url = self.wsus.as_deref()?;
        let rest = url.split_once("://").map_or(url, |(_, rest)| rest);
        let host = rest.split(['/', '?', '#']).next()?;
        // Without a login.
        Some(clean(host.rsplit('@').next()?, MAX_FIELD)).filter(|h| !h.is_empty())
    }

    /// Why nobody knows what is missing. The script does not search where
    /// Windows never did.
    fn unknown(&self) -> Option<String> {
        if let Some(code) = self.errors.get("updates") {
            return Some(explain(code));
        }
        if let Some(code) = self.errors.get("automatic") {
            return Some(format!("its last search is not known: {}", explain(code)));
        }
        if self.searched_unix.unwrap_or(0) == 0 {
            return Some("Windows has not searched for updates yet".into());
        }
        match self.result {
            // Succeeded, and succeeded with errors.
            Some(2 | 3) if self.cached => None,
            Some(2 | 3) => Some("Windows no longer has what its last search found".into()),
            // Set before the search, and still there if it did not end in time.
            Some(-1) => Some("Windows took too long to say what is missing".into()),
            Some(code) => Some(format!("Windows Update failed with the result {code}")),
            None => Some("Windows Update gave no result".into()),
        }
    }

    fn pending(self) -> Pending {
        let mut out = Pending {
            manager: MANAGER,
            installed_unix: self.installed_unix.filter(|t| *t > 0),
            ..Default::default()
        };
        if let Some(unknown) = self.unknown() {
            return Pending { unknown, ..out };
        }
        let source = self
            .server()
            .map_or("Windows Update".into(), |s| format!("WSUS {s}"));
        let all: Vec<Update> = self
            .updates
            .into_iter()
            .filter(|u| !u.has(DEFINITION_UPDATES))
            .map(|u| u.update(&source))
            .collect();
        out.updates_total = all.len();
        out.security_total = all.iter().filter(|u| u.security == "yes").count();
        out.updates = all;
        // Those that fix something first, should there be too many.
        out.updates.sort_by_key(|u| u.security != "yes");
        out.updates.truncate(MAX_UPDATES);
        out
    }
}

impl Found {
    fn has(&self, category: &str) -> bool {
        self.categories
            .iter()
            .any(|c| c.eq_ignore_ascii_case(category))
    }

    fn update(self, source: &str) -> Update {
        let listed = self.has(SECURITY_UPDATES);
        let severity = clean(self.severity.unwrap_or_default().trim(), 40);
        let fixes = listed || !severity.is_empty();
        let kbs: Vec<String> = self.kb.iter().map(|kb| format!("KB{kb}")).collect();
        Update {
            name: clean(self.title.unwrap_or_default().trim(), MAX_FIELD),
            repository: source.to_string(),
            security: if fixes { "yes" } else { "no" },
            severity,
            advisory: clean(&kbs.join(", "), MAX_FIELD),
        }
    }
}

#[cfg(test)]
#[path = "lib_test.rs"]
mod tests;
