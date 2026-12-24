//! What is returned, bounded and cleaned.

use crate::runtime::Status;
use collector::text::{Clean, Warning};
use serde::Serialize;
use serde_json::Value;

const MAX_TEXT: usize = 512;
const MAX_PATH: usize = 1024;
const MAX_COMMAND: usize = 4096;
const MAX_LIST: usize = 200;
/// All text of one item.
const MAX_ITEM: usize = 128 * 1024;

#[derive(Serialize, Clone, Debug)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    Runtime(Found),
    Container(Box<Container>),
    Image(Box<Image>),
    Warning(Warning),
}

/// Found is what became of asking a runtime.
#[derive(Serialize, Clone, Debug)]
pub struct Found {
    pub runtime: &'static str,
    pub status: Status,
    /// Why it could not be asked, or what it does not tell.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub message: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub version: String,
    /// Where the Docker API listens without client certificates.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub open_api: Vec<String>,
}

#[derive(Serialize, Clone, Debug, Default, PartialEq)]
pub struct Port {
    pub host_ip: String,
    /// 0 when it is not published.
    pub host_port: u16,
    pub container_port: u16,
    pub protocol: String,
}

#[derive(Serialize, Clone, Debug, Default, PartialEq)]
pub struct Mount {
    /// bind, volume, tmpfs and so on.
    pub kind: String,
    pub source: String,
    pub destination: String,
    pub writable: bool,
}

#[derive(Serialize, Clone, Debug, Default, PartialEq)]
pub struct Label {
    pub name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub value: Option<String>,
}

#[derive(Serialize, Clone, Debug, Default)]
pub struct Container {
    pub runtime: &'static str,
    pub id: String,
    pub name: String,
    /// namespace/name of its Kubernetes pod.
    pub pod: String,
    pub image: String,
    pub image_id: String,
    /// running, exited, created, paused and so on.
    pub state: String,
    /// RFC 3339, empty when it has not happened.
    pub created: String,
    pub started: String,
    pub finished: String,
    pub command: String,
    /// Empty is the image's default, which is root unless it says otherwise.
    pub user: String,
    pub restart: String,
    pub ports: Vec<Port>,
    pub mounts: Vec<Mount>,
    pub networks: Vec<String>,
    pub labels: Vec<Label>,
    pub privileged: bool,
    /// Namespaces shared with the host: network, pid, ipc, uts, user.
    pub host_namespaces: Vec<&'static str>,
    /// Without CAP_.
    pub cap_add: Vec<String>,
    pub cap_drop: Vec<String>,
    pub read_only_rootfs: bool,
    /// What is switched off or replaced, such as seccomp=unconfined.
    pub security: Vec<String>,
    pub devices: Vec<String>,
    pub truncated: bool,
}

#[derive(Serialize, Clone, Debug, Default)]
pub struct Image {
    pub runtime: &'static str,
    pub id: String,
    /// None: the image is dangling.
    pub tags: Vec<String>,
    pub digests: Vec<String>,
    pub size: u64,
    pub created: String,
    pub truncated: bool,
}

/// Labels whose values are kept: they say what a container belongs to.
const KEPT_LABELS: [&str; 5] = [
    "com.docker.compose.project",
    "com.docker.compose.service",
    "io.kubernetes.pod.name",
    "io.kubernetes.pod.namespace",
    "io.kubernetes.container.name",
];

pub fn labels(v: &Value) -> Vec<Label> {
    let Some(map) = v.as_object() else {
        return Vec::new();
    };
    let value = |name: &str, v: &Value| {
        let kept = KEPT_LABELS.contains(&name);
        v.as_str().filter(|_| kept).map(str::to_string)
    };
    map.iter()
        .map(|(name, v)| Label {
            name: name.clone(),
            value: value(name, v),
        })
        .collect()
}

/// pod is namespace/name of the pod that labels belong to.
pub fn pod(labels: &Value) -> String {
    let label = |name: &str| labels.get(name).and_then(Value::as_str).unwrap_or_default();
    match (
        label("io.kubernetes.pod.namespace"),
        label("io.kubernetes.pod.name"),
    ) {
        ("", name) => name.to_string(),
        (ns, name) => format!("{ns}/{name}"),
    }
}

/// command joins arguments into one line, quoting those with a space.
pub fn command<'a>(args: impl Iterator<Item = &'a str>) -> String {
    let quote = |a: &str| match a.is_empty() || a.contains(char::is_whitespace) {
        true => format!("'{a}'"),
        false => a.to_string(),
    };
    args.map(quote).collect::<Vec<_>>().join(" ")
}

fn cap<T>(list: &mut Vec<T>, truncated: &mut bool) {
    *truncated |= list.len() > MAX_LIST;
    list.truncate(MAX_LIST);
}

/// happened is a time, or empty for the zero time of Go.
fn happened(text: &mut Clean, s: &str) -> String {
    if s.starts_with("0001-") {
        String::new()
    } else {
        text.text(s, 64)
    }
}

impl Container {
    pub fn finish(mut self) -> Item {
        let mut text = Clean::new(MAX_ITEM);
        let mut cut = false;
        cap(&mut self.ports, &mut cut);
        cap(&mut self.mounts, &mut cut);
        cap(&mut self.labels, &mut cut);
        for list in [
            &mut self.networks,
            &mut self.cap_add,
            &mut self.cap_drop,
            &mut self.security,
            &mut self.devices,
        ] {
            cap(list, &mut cut);
        }
        // What the rules look at comes first, so that the bound on all text
        // cuts something else.
        for m in &mut self.mounts {
            m.kind = text.text(&m.kind, 32);
            m.source = text.text(&m.source, MAX_PATH);
            m.destination = text.text(&m.destination, MAX_PATH);
        }
        for list in [
            &mut self.cap_add,
            &mut self.cap_drop,
            &mut self.security,
            &mut self.devices,
            &mut self.networks,
        ] {
            for s in list {
                *s = text.text(s, MAX_TEXT);
            }
        }
        for p in &mut self.ports {
            p.host_ip = text.text(&p.host_ip, 64);
            p.protocol = text.text(&p.protocol, 16);
        }
        for s in [
            &mut self.name,
            &mut self.pod,
            &mut self.image,
            &mut self.image_id,
            &mut self.state,
            &mut self.user,
            &mut self.restart,
        ] {
            *s = text.text(s, MAX_TEXT);
        }
        for s in [&mut self.created, &mut self.started, &mut self.finished] {
            *s = happened(&mut text, s);
        }
        self.command = text.text(&self.command, MAX_COMMAND);
        for l in &mut self.labels {
            l.name = text.text(&l.name, MAX_TEXT);
            l.value = l.value.take().map(|v| text.text(&v, MAX_TEXT));
        }
        self.truncated = cut || text.truncated;
        Item::Container(Box::new(self))
    }
}

impl Image {
    pub fn finish(mut self) -> Item {
        let mut text = Clean::new(MAX_ITEM);
        let mut cut = false;
        for list in [&mut self.tags, &mut self.digests] {
            cap(list, &mut cut);
            for s in list {
                *s = text.text(s, MAX_TEXT);
            }
        }
        self.created = happened(&mut text, &self.created);
        self.truncated = cut || text.truncated;
        Item::Image(Box::new(self))
    }
}

/// too_large replaces an item that does not fit a page.
pub fn too_large(item: &Item) -> Item {
    let name = match item {
        Item::Runtime(f) => f.runtime.to_string(),
        Item::Container(c) => format!("{} container {} ({})", c.runtime, c.name, c.id),
        Item::Image(i) => format!("{} image {}", i.runtime, i.id),
        Item::Warning(w) => w.path.clone(),
    };
    Item::Warning(Warning::new(
        "item_too_large",
        &name,
        0,
        "not listed: too large for a page of this size",
    ))
}
