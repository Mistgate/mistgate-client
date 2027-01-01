//! What is wrong with the background service of a Mac, and the buttons that mend it. What the page says to each answer is in
//! src/mac-service.ts.
//!
//! A build that may not ask for the rights of an administrator says nothing of the service: its window has none of these
//! screens, and the service is installed in a terminal.
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::sync::Mutex;
use std::time::Duration;

use objc2::msg_send;
use objc2::runtime::AnyClass;
use objc2_foundation::{NSString, NSURL};
use serde_json::{json, Value};
use tauri::{AppHandle, Emitter, Manager, Runtime};

use crate::bridge::{log_bridge, BridgeState, SOCKET_PATH};
use crate::elevate_mac::{self, Outcome, Work, APP};

const PROGRAM: &str = "/Library/Mistgate/mistgate-clientd";
const JOB: &str = "/Library/LaunchDaemons/net.mistgate.clientd.plist";
/// "Login Items" of System Settings, where a person turns a service off and on.
pub const LOGIN_ITEMS: &str = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension";
/// The service hangs up on an account that it does not serve. Once may be a service that was just stopped.
const REFUSALS: u32 = 3;

/// What an installation leaves: the service's program and the job that has it started.
#[derive(Clone, Copy, Debug, PartialEq)]
struct Files {
    program: bool,
    job: bool,
}

impl Files {
    fn now() -> Self {
        let there = |path: &str| std::fs::symlink_metadata(path).is_ok();
        Files { program: there(PROGRAM), job: there(JOB) }
    }
    fn whole(self) -> bool {
        self.program && self.job
    }
}

/// All that the reason is made of.
#[derive(Clone, Debug)]
struct Seen {
    /// its version, when it answers
    answers: Option<String>,
    /// the window has tried to reach it
    tried: bool,
    /// how many times in a row it has hung up without a word
    refused: u32,
    /// "" where the app belongs, else "place" or "home"
    place: &'static str,
    newer_macos: bool,
    files: Files,
    /// turned off in the settings of macOS
    off: bool,
}

/// One of the reasons of src/mac-service.ts; None: not known yet. `found` is what the last installation came upon ("old" or
/// "list"), which cannot be seen from here.
fn reason(seen: &Seen, found: &'static str) -> Option<&'static str> {
    if let Some(service) = &seen.answers {
        return Some(if seen.newer_macos {
            "macos-on"
        } else if earlier(service, env!("CARGO_PKG_VERSION")) {
            "outdated"
        } else {
            ""
        });
    }
    if !seen.place.is_empty() {
        return Some(seen.place);
    }
    if !seen.tried {
        return None;
    }
    if seen.files.program && !found.is_empty() {
        return Some(found);
    }
    if !seen.files.whole() {
        return Some(if seen.newer_macos { "macos" } else { "absent" });
    }
    if seen.off {
        return Some("off");
    }
    if seen.newer_macos {
        return Some("macos-down");
    }
    match seen.refused {
        0 => Some("down"),
        REFUSALS.. => Some("account"),
        _ => None,
    }
}

/// Of two versions in our form, "1.2.3" or "1.2.3-dev.4". One that cannot be read is not earlier: nothing is offered then.
fn earlier(this: &str, than: &str) -> bool {
    fn parts(version: &str) -> Option<[u32; 4]> {
        let (release, trial) = version.split_once("-dev.").map_or((version, None), |(release, trial)| (release, Some(trial)));
        let mut numbers = release.split('.').map(|part| part.parse::<u32>().ok());
        let [major, minor, patch] = [numbers.next()??, numbers.next()??, numbers.next()??];
        if numbers.next().is_some() {
            return None;
        }
        // the release comes after its trial builds
        Some([major, minor, patch, trial.map_or(Some(u32::MAX), |trial| trial.parse().ok())?])
    }
    parts(this).zip(parts(than)).is_some_and(|(this, than)| this < than)
}

/// What the page is told of a piece of work that is over. The codes are those of core/cmd/mistgate-clientd/commands_darwin.go.
/// 1 and no known answer do not say how far it got, so that is looked at: `before` and `after` are the service's files, and
/// `listens` says whether it takes calls.
fn answer(work: Work, outcome: Outcome, before: Files, after: Files, listens: impl FnOnce() -> bool) -> &'static str {
    let removal = matches!(work, Work::Remove | Work::RemoveWithData);
    match outcome {
        Outcome::Done => "done",
        Outcome::Declined => "denied",
        Outcome::Failed(10) if !removal => "list",
        Outcome::Failed(14) if !removal => "old",
        Outcome::Failed(12) if removal => "part",
        Outcome::Failed(13) if removal => "data",
        Outcome::Failed(1) | Outcome::Unknown => match work {
            // only the data was left to erase
            Work::RemoveWithData if !before.program && !before.job => "data",
            Work::Remove | Work::RemoveWithData if !after.whole() => "part",
            // it stops the service and starts it again, and may have failed between the two
            Work::AllowMe if !listens() => "down",
            _ => "failed",
        },
        Outcome::Failed(_) | Outcome::NotAsked => "failed",
    }
}

fn see(bridge: &BridgeState) -> Seen {
    let attempts = bridge.attempts();
    let files = Files::now();
    Seen {
        answers: bridge.is_up().then_some(attempts.version),
        tried: attempts.any,
        refused: attempts.refused,
        place: place(&std::env::current_exe().unwrap_or_default(), std::env::var_os("HOME").as_ref().map(Path::new)),
        newer_macos: elevate_mac::newer_macos(),
        files,
        off: files.whole() && !bridge.is_up() && turned_off(JOB),
    }
}

/// The service answers the app in this one place only (core/internal/ipc/user_access.go).
fn place(program: &Path, home: Option<&Path>) -> &'static str {
    if program == Path::new(APP) {
        ""
    } else if home.is_some_and(|home| program.starts_with(home.join("Applications"))) {
        "home"
    } else {
        "place"
    }
}

#[link(name = "ServiceManagement", kind = "framework")]
extern "C" {}

/// Whether macOS waits for the person to turn the job on again, by its own word (SMAppService, since macOS 13).
fn turned_off(job: &str) -> bool {
    const REQUIRES_APPROVAL: isize = 2;
    AnyClass::get(c"SMAppService").is_some_and(|class| {
        let job = NSURL::fileURLWithPath(&NSString::from_str(job));
        let status: isize = unsafe { msg_send![class, statusForLegacyURL: &*job] };
        status == REQUIRES_APPROVAL
    })
}

/// Whether the service takes calls, whoever it then talks to. It gets a moment: launchd may be starting it.
fn listens() -> bool {
    (0..15).any(|turn| {
        std::thread::sleep(Duration::from_millis(if turn == 0 { 0 } else { 200 }));
        UnixStream::connect(SOCKET_PATH).is_ok()
    })
}

struct Known {
    found: &'static str,
    said: Option<&'static str>,
}
static KNOWN: Mutex<Known> = Mutex::new(Known { found: "", said: None });

/// Looks, and tells the page when that is something new. The answer is what the page was told last.
fn tell<R: Runtime>(app: &AppHandle<R>) -> Option<&'static str> {
    let bridge = app.try_state::<BridgeState>().filter(|_| elevate_mac::may_ever_ask())?;
    let mut known = KNOWN.lock().unwrap(); // held while it looks: what is told last is what was seen last
    let seen = see(&bridge);
    if seen.answers.is_some() {
        known.found = "";
    }
    let now = reason(&seen, known.found);
    if now.is_some() && now != known.said {
        known.said = now;
        let _ = app.emit("mg://mac-service", json!({"reason": now}));
    }
    known.said
}

/// The bridge calls it after each attempt to reach the service.
pub fn look<R: Runtime>(app: &AppHandle<R>) {
    if elevate_mac::may_ever_ask() {
        let app = app.clone();
        tauri::async_runtime::spawn_blocking(move || tell(&app));
    }
}

/// Why this work is not begun: nobody would be asked, however often it is tried, or it would turn on what the person has
/// turned off.
fn not_begun(work: Work, newer_macos: bool, files: Files, off: impl FnOnce() -> bool) -> Option<&'static str> {
    if newer_macos {
        Some(if files.whole() { "macos-down" } else { "macos" })
    } else if matches!(work, Work::Install) && files.whole() && off() {
        Some("off")
    } else {
        None
    }
}

fn perform(app: &AppHandle, work: Work, lang: &str) -> &'static str {
    let before = Files::now();
    if let Some(why) = not_begun(work, elevate_mac::newer_macos(), before, || turned_off(JOB)) {
        tell(app);
        return why;
    }
    let strange = elevate_mac::strange_names();
    if !strange.is_empty() {
        log_bridge(app, &format!("no rights are asked for: the environment has {}", strange.join(", ")));
    }
    let said = answer(work, elevate_mac::run(work, lang), before, Files::now(), listens);
    match said {
        "old" | "list" => KNOWN.lock().unwrap().found = said,
        "done" => KNOWN.lock().unwrap().found = "",
        _ => {}
    }
    tell(app); // before the answer: the page shows what has changed meanwhile
    said
}

/// The page's only way here. It names one of a few pieces of work and the language of the system's request, nothing else.
#[tauri::command]
pub async fn mac_service(app: AppHandle, act: String, lang: Option<String>) -> Value {
    let work = match act.as_str() {
        "install" => Some(Work::Install),
        "allow" => Some(Work::AllowMe),
        "remove" => Some(Work::Remove),
        "erase" => Some(Work::RemoveWithData),
        _ => None,
    };
    let done = tauri::async_runtime::spawn_blocking(move || match (work, act.as_str()) {
        (Some(work), _) => json!(perform(&app, work, lang.as_deref().unwrap_or_default())),
        (None, "state") => {
            #[cfg(debug_assertions)]
            elevate_mac::tell_environment();
            json!({"reason": tell(&app)})
        }
        (None, "settings") => json!(if crate::mac::open(LOGIN_ITEMS) { "done" } else { "failed" }),
        _ => json!("failed"),
    });
    done.await.unwrap_or_else(|_| json!("failed"))
}

#[cfg(test)]
mod tests {
    use super::*;

    const ALL: Files = Files { program: true, job: true };
    const NONE: Files = Files { program: false, job: false };
    const WORKS: [Work; 4] = [Work::Install, Work::AllowMe, Work::Remove, Work::RemoveWithData];

    /// A service that is installed, in its place, and does not answer.
    fn silent() -> Seen {
        Seen { answers: None, tried: true, refused: 0, place: "", newer_macos: false, files: ALL, off: false }
    }

    #[test]
    fn what_is_wrong_with_the_service() {
        let own = Some(env!("CARGO_PKG_VERSION").to_string());
        let program = Files { program: true, job: false };
        for (what, seen, found, want) in [
            ("it works", Seen { answers: own.clone(), ..silent() }, "", Some("")),
            ("it works, whatever was found before", Seen { answers: own.clone(), ..silent() }, "list", Some("")),
            ("older than the app", Seen { answers: Some("0.0.1".into()), ..silent() }, "", Some("outdated")),
            ("later than the app", Seen { answers: Some("99.0.0".into()), ..silent() }, "", Some("")),
            ("it works on a newer macOS", Seen { answers: Some("0.0.1".into()), newer_macos: true, ..silent() }, "", Some("macos-on")),
            ("silent", silent(), "", Some("down")),
            ("before the first attempt", Seen { tried: false, ..silent() }, "", None),
            ("hung up once", Seen { refused: 1, ..silent() }, "", None),
            ("hung up twice", Seen { refused: 2, ..silent() }, "", None),
            ("hung up three times", Seen { refused: 3, ..silent() }, "", Some("account")),
            ("hangs up on everybody, and the list is known to be damaged", Seen { refused: 7, ..silent() }, "list", Some("list")),
            ("an old one is in the way", silent(), "old", Some("old")),
            ("an old one without its job", Seen { files: program, ..silent() }, "old", Some("old")),
            ("the old one is gone", Seen { files: NONE, ..silent() }, "old", Some("absent")),
            ("not installed", Seen { files: NONE, ..silent() }, "", Some("absent")),
            ("installed in part", Seen { files: program, ..silent() }, "", Some("absent")),
            ("not installed, a newer macOS", Seen { files: NONE, newer_macos: true, ..silent() }, "", Some("macos")),
            ("silent, a newer macOS", Seen { newer_macos: true, refused: 3, ..silent() }, "", Some("macos-down")),
            ("turned off", Seen { off: true, ..silent() }, "", Some("off")),
            ("turned off, a newer macOS", Seen { off: true, newer_macos: true, ..silent() }, "", Some("off")),
            ("not in Applications", Seen { place: "place", files: NONE, tried: false, ..silent() }, "", Some("place")),
            ("in the person's own Applications", Seen { place: "home", refused: 3, ..silent() }, "", Some("home")),
        ] {
            assert_eq!(reason(&seen, found), want, "{what}");
        }
    }

    #[test]
    fn what_came_of_the_work() {
        let same = |work, outcome| answer(work, outcome, ALL, ALL, || true);
        for work in WORKS {
            assert_eq!(same(work, Outcome::Done), "done");
            assert_eq!(same(work, Outcome::Declined), "denied");
            for outcome in [Outcome::NotAsked, Outcome::Failed(1), Outcome::Failed(11), Outcome::Failed(71), Outcome::Unknown] {
                let what = format!("{work:?} {outcome:?}");
                assert_eq!(same(work, outcome), "failed", "{what}");
            }
        }
        for work in [Work::Install, Work::AllowMe] {
            assert_eq!(same(work, Outcome::Failed(10)), "list");
            assert_eq!(same(work, Outcome::Failed(14)), "old");
        }
        for work in [Work::Remove, Work::RemoveWithData] {
            assert_eq!(same(work, Outcome::Failed(12)), "part");
            assert_eq!(same(work, Outcome::Failed(13)), "data");
        }
    }

    #[test]
    fn a_service_that_was_left_stopped_is_told_from_an_account_that_was_not_let_in() {
        for outcome in [Outcome::Failed(1), Outcome::Unknown] {
            assert_eq!(answer(Work::AllowMe, outcome, ALL, ALL, || false), "down");
        }
        // nothing was run: whether it is silent says nothing of this
        for outcome in [Outcome::Declined, Outcome::NotAsked, Outcome::Failed(71)] {
            assert_ne!(answer(Work::AllowMe, outcome, ALL, ALL, || panic!("it was looked at")), "down");
        }
        assert_eq!(answer(Work::Install, Outcome::Failed(1), ALL, ALL, || false), "failed");
    }

    #[test]
    fn a_removal_that_was_cut_off_is_told_from_one_that_did_not_begin() {
        let halves = [Files { program: true, job: false }, Files { program: false, job: true }, NONE];
        for work in [Work::Remove, Work::RemoveWithData] {
            for after in halves {
                for (code, want) in [(1, "part"), (71, "failed")] {
                    assert_eq!(answer(work, Outcome::Failed(code), ALL, after, || true), want, "{work:?} {code} {after:?}");
                }
                assert_eq!(answer(work, Outcome::Unknown, ALL, after, || true), "part", "{work:?} {after:?}");
            }
        }
        // the service had gone before, and only its data was to be erased
        assert_eq!(answer(Work::RemoveWithData, Outcome::Failed(1), NONE, NONE, || false), "data");
    }

    #[test]
    fn what_is_not_begun() {
        let half = Files { program: true, job: false };
        for work in WORKS {
            // an update of Mistgate is the only way on: "try again" would be no advice
            assert_eq!(not_begun(work, true, ALL, || true), Some("macos-down"), "{work:?}");
            assert_eq!(not_begun(work, true, half, || false), Some("macos"), "{work:?}");
            assert_eq!(not_begun(work, false, ALL, || false), None, "{work:?}");
            assert_eq!(not_begun(work, false, ALL, || true), matches!(work, Work::Install).then_some("off"), "{work:?}");
            assert_eq!(not_begun(work, false, NONE, || true), None, "{work:?}: what macOS keeps of a service that is gone");
        }
    }

    #[test]
    fn versions_are_told_apart() {
        for (this, than) in [("0.1.9", "0.1.15"), ("0.1.15-dev.2", "0.1.15-dev.10"), ("0.1.15-dev.3", "0.1.15"), ("0.1.15", "0.2.0-dev.1")] {
            assert!(earlier(this, than) && !earlier(than, this) && !earlier(this, this), "{this} {than}");
        }
        for other in ["", "0.1", "0.1.1.1", "0.1.x", "0.1.1-beta", "0.1.1-dev."] {
            assert!(!earlier(other, "9.0.0") && !earlier("0.0.1", other), "{other}");
        }
    }

    #[test]
    fn the_place_of_the_app() {
        let home = Some(Path::new("/Users/anna"));
        for (program, want) in [
            (APP, ""),
            ("/Users/anna/Applications/Mistgate.app/Contents/MacOS/mistgate", "home"),
            ("/Users/anna/Applications2/Mistgate.app/Contents/MacOS/mistgate", "place"),
            ("/Users/anna/Downloads/Mistgate.app/Contents/MacOS/mistgate", "place"),
            ("/Applications/Other.app/Contents/MacOS/mistgate", "place"),
            ("", "place"),
        ] {
            assert_eq!(place(Path::new(program), home), want, "{program}");
        }
        assert_eq!(place(Path::new(APP), None), "");
    }

    #[test]
    fn macos_says_whether_a_job_is_turned_off() {
        assert!(AnyClass::get(c"SMAppService").is_some());
        assert!(!turned_off("/Library/LaunchDaemons/net.mistgate.no-such-job.plist"));
    }

    /// What the window says of the real service. .github/macos-service.sh starts this from the app's own place, in each state
    /// that it brings the service to.
    #[test]
    #[ignore = "for .github/macos-service.sh"]
    fn the_reason_of_the_installed_service() {
        let want = std::env::var("MISTGATE_REASON").unwrap();
        let app = tauri::test::mock_app();
        let bridge = crate::bridge::spawn(app.handle().clone());
        let mut said = None;
        for _ in 0..100 {
            let now = reason(&see(&bridge), "");
            if now.is_some() && now != said {
                println!("the reason: {now:?}");
                said = now;
            }
            std::thread::sleep(Duration::from_millis(100));
            if said == Some(want.as_str()) {
                break;
            }
        }
        assert_eq!(said, Some(want.as_str()));
        assert_eq!(listens(), std::env::var_os("MISTGATE_LISTENS").is_some());
    }
}
