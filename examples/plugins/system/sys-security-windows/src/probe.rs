//! What probe.ps1 prints. What is absent is not set on the host.

use powershell::{explain, list};
use serde::Deserialize;
use std::collections::BTreeMap;

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Probe {
    /// By the part that failed, with the HRESULT.
    errors: BTreeMap<String, String>,
    pub now_unix: i64,
    /// WinNT is a desktop, ServerNT a server, LanmanNT a domain controller.
    pub product: String,
    pub defender: Option<Defender>,
    pub firewall: Option<Firewall>,
    pub rdp: Option<Rdp>,
    pub smb1: Option<Smb1>,
    pub uac: Option<Uac>,
    pub autologon: Option<Autologon>,
    pub bitlocker: Option<BitLocker>,
    /// The SIDs of the members.
    pub administrators: Option<Vec<String>>,
    pub guest_on: Option<bool>,
}

impl Probe {
    /// Why a part could not be read.
    pub fn failed(&self, part: &str) -> Option<String> {
        self.errors.get(part).map(|code| explain(code))
    }

    pub fn domain_controller(&self) -> bool {
        self.product == "LanmanNT"
    }
}

/// A number that a policy or, without one, the host itself sets.
#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Setting {
    policy: Option<i64>,
    local: Option<i64>,
}

impl Setting {
    pub fn get(&self) -> Option<i64> {
        self.policy.or(self.local)
    }

    /// The setting for the evidence.
    pub fn say(&self, name: &str) -> String {
        let value = self.get().map_or("not set".into(), |v| v.to_string());
        let by = if self.policy.is_some() {
            ", set by a policy"
        } else {
            ""
        };
        format!("{name} = {value}{by}")
    }
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Defender {
    /// Of the service: absent if there is no Defender.
    pub start: Option<i64>,
    pub running: bool,
    pub realtime_off: Setting,
    pub off: Setting,
    pub passive: Setting,
    pub forced_passive: Option<i64>,
    pub signatures_unix: Option<i64>,
    /// The GUIDs of the antivirus programs that registered. Desktops only.
    #[serde(deserialize_with = "list")]
    pub registered: Vec<String>,
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Firewall {
    pub running: bool,
    /// Domain, private, public.
    #[serde(deserialize_with = "list")]
    pub profiles: Vec<Profile>,
}

#[derive(Deserialize, Default)]
#[serde(default, rename_all = "PascalCase")]
pub struct Profile {
    pub enable_firewall: Setting,
    pub default_inbound_action: Setting,
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Rdp {
    pub denied: Setting,
    pub nla: Setting,
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Smb1 {
    /// Of the service that shares files.
    pub start: Option<i64>,
    pub value: Option<i64>,
    pub driver: bool,
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Uac {
    pub enabled: Option<i64>,
    pub prompt: Option<i64>,
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct Autologon {
    pub on: String,
    /// Whether the registry has a password. The password stays on the host.
    pub password: bool,
}

#[derive(Deserialize, Default)]
#[serde(default)]
pub struct BitLocker {
    /// The kind of case, by SMBIOS.
    pub enclosure: Option<i64>,
    pub protection: Option<i64>,
}
