//! collect_containers: every container and image of every runtime. Paged;
//! see docs/plugins/COLLECTORS.md.
//!
//! Each page lists the IDs again and goes on after the last one it returned,
//! in the order of the IDs, so what comes and goes in between moves nothing
//! else.

use crate::awake::Asker;
use crate::item::{too_large, Found, Item};
use crate::runtime::{gone, valid_id, Ask, Commands, Failure, Runtime, Status, RUNTIMES};
use crate::{cri, engine};
use collector::host::{ExecOutput, Host};
use collector::page::{Full, Page};
use collector::text::{clean, Warning};
use serde::{Deserialize, Serialize};
use serde_json::Value;

/// How many are inspected at once, and on one page.
const BATCH: usize = 20;

#[derive(Deserialize, Default)]
pub struct Request {
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub max_items: usize,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Serialize)]
pub struct Response {
    pub items: Vec<Item>,
    /// Pass it back as cursor, until done.
    pub next_cursor: String,
    pub done: bool,
    /// An item was replaced by a warning because it does not fit a page.
    pub truncated: bool,
}

#[derive(Serialize, Deserialize, Default, Clone, Copy, PartialEq, Debug)]
enum Phase {
    #[default]
    Containers,
    Images,
}

/// Where the next page starts. It comes from the caller, so none of it goes
/// into a command: after is only compared.
#[derive(Serialize, Deserialize, Default, Clone, Debug)]
struct Cursor {
    runtime: usize,
    phase: Phase,
    /// Of the last one returned; empty at the start of the phase.
    after: String,
}

/// The cursor's `after` once the runtime itself is returned: before any ID.
const TOLD: &str = "\0";

pub fn collect(
    host: &dyn Host,
    commands: &dyn Commands,
    req: &Request,
) -> Result<Response, String> {
    let mut at = Cursor::default();
    if !req.cursor.is_empty() {
        at = serde_json::from_str(&req.cursor).map_err(|e| format!("bad cursor: {e}"))?;
    }
    let page = Page::new(host, req.max_items, req.max_bytes, too_large);
    let asker = Asker { host, commands };
    let mut c = Collector { asker, page };
    let next = c.fill(at);
    let next_cursor = next.as_ref().and_then(|c| serde_json::to_string(c).ok());
    Ok(Response {
        truncated: c.page.truncated,
        items: c.page.items,
        done: next.is_none(),
        next_cursor: next_cursor.unwrap_or_default(),
    })
}

struct Collector<'a> {
    asker: Asker<'a>,
    page: Page<'a, Item>,
}

/// Why a phase ended: with the page, to go on after an ID, or for good.
enum Stop {
    Page(String),
    Runtime,
}

impl Collector<'_> {
    /// A page has one phase of one runtime: up to three commands of ten seconds
    /// each, which fits the 40 seconds that the server gives a page.
    fn fill(&mut self, at: Cursor) -> Option<Cursor> {
        let runtime = RUNTIMES.get(at.runtime).copied()?;
        let done = match at.phase {
            Phase::Containers => self.containers(runtime, &at.after),
            Phase::Images => self.images(runtime, &at.after),
        };
        let next = match (done, at.phase) {
            (Err(Stop::Page(after)), _) => Cursor { after, ..at },
            (Ok(()), Phase::Containers) => Cursor {
                phase: Phase::Images,
                after: String::new(),
                ..at
            },
            (Ok(()), Phase::Images) | (Err(Stop::Runtime), _) => Cursor {
                runtime: at.runtime + 1,
                ..Default::default()
            },
        };
        (next.runtime < RUNTIMES.len()).then_some(next)
    }

    fn push(&mut self, item: Item, after: &str) -> Result<(), Stop> {
        self.page
            .push(item)
            .map_err(|Full| Stop::Page(after.to_string()))
    }

    /// containers starts with what became of asking the runtime.
    fn containers(&mut self, runtime: Runtime, after: &str) -> Result<(), Stop> {
        let ids = version(runtime, &self.asker)
            .and_then(|found| Ok((found, self.ids(runtime, Ask::Containers)?)));
        let mut after = after;
        let ids = match ids {
            Err(f) if after.is_empty() => {
                let found = Found {
                    runtime: runtime.name(),
                    status: f.status,
                    message: f.message,
                    version: String::new(),
                    open_api: Vec::new(),
                };
                self.push(Item::Runtime(found), "")?;
                return Err(Stop::Runtime);
            }
            Err(f) => {
                let msg = format!(
                    "it stopped answering, so the rest is missing: {}",
                    f.message
                );
                self.push(warning(runtime, "runtime", &msg), after)?;
                return Err(Stop::Runtime);
            }
            Ok((found, ids)) => {
                if after.is_empty() {
                    self.push(Item::Runtime(found), "")?;
                    after = TOLD;
                }
                ids
            }
        };
        self.batch(runtime, Ask::InspectContainers, ids, after)
    }

    fn images(&mut self, runtime: Runtime, after: &str) -> Result<(), Stop> {
        if runtime == Runtime::Cri {
            return self.cri_images(after);
        }
        match self.ids(runtime, Ask::Images) {
            Ok(ids) => self.batch(runtime, Ask::InspectImages, ids, after),
            Err(f) => self.no_images(runtime, &f, after),
        }
    }

    fn no_images(&mut self, runtime: Runtime, f: &Failure, after: &str) -> Result<(), Stop> {
        let msg = format!("the images could not be listed: {}", f.message);
        self.push(warning(runtime, "images", &msg), after)
    }

    /// cri_images: crictl says all about the images when it lists them.
    fn cri_images(&mut self, after: &str) -> Result<(), Stop> {
        let listed =
            ask(Runtime::Cri, &self.asker, Ask::Images, &[]).map(|out| documents(&out.stdout));
        let mut images = match listed {
            Ok(docs) => docs
                .iter()
                .flat_map(|d| engine::list_at(d, "/images"))
                .map(cri::image)
                .collect::<Vec<_>>(),
            Err(f) => return self.no_images(Runtime::Cri, &f, after),
        };
        images.sort_by(|a, b| a.id.cmp(&b.id));
        let mut last = after.to_string();
        for image in images.into_iter().filter(|i| i.id.as_str() > after) {
            let id = image.id.clone();
            self.push(image.finish(), &last)?;
            last = id;
        }
        Ok(())
    }

    /// ids are sorted and without repetitions.
    fn ids(&mut self, runtime: Runtime, what: Ask) -> Result<Vec<String>, Failure> {
        let out = ask(runtime, &self.asker, what, &[])?;
        let mut ids: Vec<String> = out.stdout.split_whitespace().map(engine::bare_id).collect();
        ids.sort();
        ids.dedup();
        Ok(ids)
    }

    /// batch inspects the next few and ends the page if there are more.
    fn batch(
        &mut self,
        runtime: Runtime,
        what: Ask,
        ids: Vec<String>,
        after: &str,
    ) -> Result<(), Stop> {
        let left: Vec<&str> = ids
            .iter()
            .map(String::as_str)
            .filter(|id| *id > after)
            .collect();
        let now = &left[..left.len().min(BATCH)];
        let mut last = after;
        for (id, item) in now.iter().zip(self.inspect(runtime, what, now)) {
            if let Some(item) = item {
                self.push(item, last)?;
            }
            last = id;
        }
        match left.len() > now.len() {
            true => Err(Stop::Page(last.to_string())),
            false => Ok(()),
        }
    }

    /// inspect gives an item or a warning for each ID, and nothing for one
    /// that is gone by now. When asking about all fails, it asks one by one,
    /// so that a single bad one does not hide the others.
    fn inspect(&self, runtime: Runtime, what: Ask, ids: &[&str]) -> Vec<Option<Item>> {
        let mut found: Vec<Option<Item>> = ids.iter().map(|_| None).collect();
        let good: Vec<&str> = ids.iter().copied().filter(|id| valid_id(id)).collect();
        let all = match good.is_empty() {
            true => Ok(ExecOutput::default()),
            false => runtime.run(&self.asker, what, &good),
        };
        let mut hung = matches!(&all, Ok(out) if out.exit_code == -1);
        let docs = all.map(|out| documents(&out.stdout)).unwrap_or_default();
        for (slot, id) in found.iter_mut().zip(ids) {
            *slot = match docs.iter().find_map(|d| item(runtime, what, d, id)) {
                Some(item) => Some(item),
                None if !valid_id(id) => {
                    let short = clean(id, 80);
                    Some(warning(
                        runtime,
                        &short,
                        "not inspected: its ID is not 64 hex digits",
                    ))
                }
                None if hung => Some(warning(
                    runtime,
                    id,
                    "not inspected: no answer within 10 seconds",
                )),
                None => self.inspect_one(runtime, what, id, &mut hung),
            };
        }
        found
    }

    fn inspect_one(&self, runtime: Runtime, what: Ask, id: &str, hung: &mut bool) -> Option<Item> {
        let failed = |msg: &str| Some(warning(runtime, id, &format!("not inspected: {msg}")));
        let out = match runtime.run(&self.asker, what, &[id]) {
            Ok(out) => out,
            Err(f) => return failed(&f.message),
        };
        if let Some(item) = documents(&out.stdout)
            .iter()
            .find_map(|d| item(runtime, what, d, id))
        {
            return Some(item);
        }
        if out.exit_code != 0 {
            if gone(&out) {
                return None;
            }
            let f = Failure::of(&out);
            *hung = f.timed_out;
            return failed(&f.message);
        }
        failed(if out.stdout_truncated {
            "the answer is over 8 MiB"
        } else {
            "the answer was not understood"
        })
    }
}

/// ask runs a command that must succeed and be read whole.
fn ask(runtime: Runtime, asker: &Asker, what: Ask, ids: &[&str]) -> Result<ExecOutput, Failure> {
    let out = runtime.run(asker, what, ids)?;
    if out.exit_code != 0 {
        return Err(Failure::of(&out));
    }
    if out.stdout_truncated {
        let message = "the answer is over 8 MiB".to_string();
        return Err(Failure {
            status: Status::Error,
            message,
            timed_out: false,
        });
    }
    Ok(out)
}

fn version(runtime: Runtime, asker: &Asker) -> Result<Found, Failure> {
    let out = ask(runtime, asker, Ask::Version, &[])?;
    let docs = documents(&out.stdout);
    let text = match runtime {
        Runtime::Cri => cri_version(&out.stdout),
        _ => docs
            .first()
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_string(),
    };
    // cri-dockerd: docker has listed them.
    if runtime == Runtime::Cri && text.starts_with("docker ") {
        let message = "crictl lists the containers of Docker here".to_string();
        return Err(Failure {
            status: Status::Missing,
            message,
            timed_out: false,
        });
    }
    // Each user has containers of their own, and only root's are the
    // system's.
    let rootless = runtime == Runtime::Podman && docs.get(1).and_then(Value::as_bool) == Some(true);
    let message = match rootless {
        true => "the agent does not run as root, so only its own user's are listed",
        false => "",
    };
    Ok(Found {
        runtime: runtime.name(),
        status: Status::Ok,
        message: message.to_string(),
        version: clean(&text, 64),
        open_api: docs.get(1).map(open_api).unwrap_or_default(),
    })
}

/// cri_version is "containerd v2.4.2" from the lines crictl prints.
fn cri_version(out: &str) -> String {
    let line = |name: &str| {
        let value = out.lines().find_map(|l| l.strip_prefix(name));
        value.unwrap_or_default().trim()
    };
    format!("{} {}", line("RuntimeName:"), line("RuntimeVersion:"))
        .trim()
        .to_string()
}

/// open_api finds the addresses in the warnings of the daemon that its API
/// is accessible without encryption. The other warnings are dropped.
fn open_api(warnings: &Value) -> Vec<String> {
    let mut out: Vec<String> = Vec::new();
    for w in engine::strings_at(warnings, "") {
        let Some((_, rest)) = w.split_once("API is accessible on ") else {
            continue;
        };
        let address = clean(
            rest.split_whitespace()
                .next()
                .unwrap_or_default()
                .trim_end_matches('.'),
            200,
        );
        if out.len() < 20 && !out.contains(&address) {
            out.push(address);
        }
    }
    out
}

/// documents are the JSON values in a text, the elements of arrays one by
/// one: crictl printed several documents before it printed an array. A part
/// that is no JSON ends it.
fn documents(text: &str) -> Vec<Value> {
    let mut out = Vec::new();
    for doc in serde_json::Deserializer::from_str(text).into_iter::<Value>() {
        match doc {
            Ok(Value::Array(list)) if list.iter().all(Value::is_object) && !list.is_empty() => {
                out.extend(list)
            }
            Ok(v) => out.push(v),
            Err(_) => break,
        }
    }
    out
}

/// item reads a document if it is about this ID.
fn item(runtime: Runtime, what: Ask, doc: &Value, id: &str) -> Option<Item> {
    match (runtime, what) {
        (Runtime::Cri, _) => {
            let c = cri::container(doc);
            (c.id == id).then(|| c.finish())
        }
        (_, Ask::InspectImages) => {
            let i = engine::image(runtime, doc);
            (i.id == id).then(|| i.finish())
        }
        _ => {
            let c = engine::container(runtime, doc);
            (c.id == id).then(|| c.finish())
        }
    }
}

fn warning(runtime: Runtime, what: &str, msg: &str) -> Item {
    Item::Warning(Warning::new(
        "not_collected",
        &format!("{} {what}", runtime.name()),
        0,
        msg,
    ))
}

#[cfg(test)]
mod tests;
