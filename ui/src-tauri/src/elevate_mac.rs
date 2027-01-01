//! The rights of an administrator on a Mac. Only an app with the signature of the developer it was built for asks for them:
//! the team and the service's own code are named when the app is built, and without them, or at any doubt, nobody is asked.
//! What root then runs is elevate_mac.pl, which is a part of the window, with one of a few fixed commands.
//!
//! The window asks by itself, through the system's Authorization Services. Not through osascript: that one loads additions out
//! of the account's own folder, and such a one may put its own command in the place of ours.
//!
//! What the page asks for comes here through mac_service.rs.
use std::ffi::{c_char, c_int, c_void, CStr, CString};
use std::os::unix::fs::MetadataExt;
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};

pub const APP: &str = "/Applications/Mistgate.app/Contents/MacOS/mistgate";
const SERVICE: &str = "/Applications/Mistgate.app/Contents/Resources/mistgate-clientd";
const FOLDER: &str = "/Library/Mistgate";
const APP_NAME: &str = "net.mistgate.client";
const SERVICE_NAME: &str = "net.mistgate.clientd";
const AS_ROOT: &str = include_str!("elevate_mac.pl");

type Status = i32;
type Authorization = *const c_void;
/// AuthorizationExecuteWithPrivileges: Apple calls it outdated and names nothing else that runs one command as root.
type Execute = unsafe extern "C" fn(Authorization, *const c_char, u32, *const *const c_char, *mut *mut c_void) -> Status;

/// AuthorizationItem and AuthorizationItemSet of Security/Authorization.h.
#[repr(C)]
struct Item {
    name: *const c_char,
    length: usize,
    value: *const c_void,
    flags: u32,
}
#[repr(C)]
struct Items {
    count: u32,
    items: *const Item,
}

const RIGHT: &CStr = c"system.privilege.admin"; // kAuthorizationRightExecute
const PROMPT: &CStr = c"prompt"; // kAuthorizationEnvironmentPrompt
const INTERACTION_ALLOWED: u32 = 1;
const EXTEND_RIGHTS: u32 = 1 << 1;
const DESTROY_RIGHTS: u32 = 1 << 3;
const DENIED: Status = -60005;
const CANCELED: Status = -60006;
const NOBODY_TO_ASK: Status = -60007;

#[link(name = "Security", kind = "framework")]
extern "C" {
    fn AuthorizationCreate(rights: *const Items, environment: *const Items, flags: u32, made: *mut Authorization) -> Status;
    fn AuthorizationCopyRights(of: Authorization, rights: *const Items, environment: *const Items, flags: u32, given: *mut *mut Items) -> Status;
    fn AuthorizationFree(what: Authorization, flags: u32) -> Status;
}
extern "C" {
    fn dlsym(library: *mut c_void, name: *const c_char) -> *mut c_void;
    fn fread(to: *mut c_void, size: usize, count: usize, from: *mut c_void) -> usize;
    fn fclose(file: *mut c_void) -> c_int;
    fn waitpid(pid: c_int, status: *mut c_int, options: c_int) -> c_int;
    fn sysctlbyname(name: *const c_char, old: *mut c_void, old_length: *mut usize, new: *const c_void, new_length: usize) -> c_int;
    fn _NSGetEnviron() -> *mut *mut *mut c_char;
}

/// All that the window keeps of the environment it was started with. The system's own programs that work as root for it
/// read theirs from here before env clears it for perl, and it is a matter of whoever started the window: with
/// MallocStackLogging, for one, root writes a file. A list of what is good, as nobody knows all that is not.
const KEPT: [&str; 7] = ["HOME", "USER", "LOGNAME", "TMPDIR", "__CF_USER_TEXT_ENCODING", "XPC_FLAGS", "XPC_SERVICE_NAME"];

/// The first thing in main, before there is another thread: the environment is not safe to change later.
pub fn keep_own_environment() {
    let kept = KEPT.map(|name| (name, std::env::var_os(name)));
    // emptied whole: an entry without a name or a value is one that remove_var does not know
    unsafe { **_NSGetEnviron() = std::ptr::null_mut() };
    for (name, value) in kept {
        if let Some(value) = value {
            std::env::set_var(name, value);
        }
    }
}

/// What has come into the environment since, which some library of the system may do. The names only: a value may be personal.
pub fn strange_names() -> Vec<String> {
    let readable = |name: std::ffi::OsString| name.to_string_lossy().chars().filter(|c| !c.is_control()).take(64).collect();
    std::env::vars_os().map(|(name, _)| name).filter(|name| !KEPT.iter().any(|kept| name == kept)).map(readable).collect()
}

/// A debug build says so once its page is there, and again when the system's libraries have had their time:
/// .github/macos-window.sh waits for it.
#[cfg(debug_assertions)]
pub fn tell_environment() {
    static ONCE: std::sync::Once = std::sync::Once::new();
    ONCE.call_once(|| {
        std::thread::spawn(|| {
            for after in [0, 20] {
                std::thread::sleep(std::time::Duration::from_secs(after));
                eprintln!("the page is there, {after} s: strange names {:?}", strange_names());
            }
        });
    });
}

/// The systems that give the right to root through a pipe, by the first number of their kernel: macOS 13, 14, 15 and 26.
/// It was seen on 15 and 26; for 13 and 14 it was read in Apple's source (trampolineClient.cpp of Security-60420 and
/// Security-61040), which is the same. Through a file any program of the account could take the right, so on a system that
/// nobody has looked at, a later one too, nobody is asked. A service that is there already works on.
const KNOWN: [&str; 4] = ["22", "23", "24", "25"];

fn known(kernel: &str) -> bool {
    kernel.split_once('.').is_some_and(|(first, _)| KNOWN.contains(&first))
}

/// Later than all of them: Mistgate is to be updated first. Of any other that is not known nothing is said.
fn newer(kernel: &str) -> bool {
    let number = |text: &str| text.parse::<u32>().ok();
    let first = kernel.split_once('.').and_then(|(first, _)| number(first));
    first.is_some_and(|first| KNOWN.iter().all(|known| number(known).is_some_and(|known| first > known)))
}

pub fn newer_macos() -> bool {
    kernel().is_some_and(|kernel| newer(&kernel))
}

fn kernel() -> Option<String> {
    let (mut said, mut length) = ([0u8; 64], 64);
    let failed = unsafe { sysctlbyname(c"kern.osrelease".as_ptr(), said.as_mut_ptr().cast(), &mut length, std::ptr::null(), 0) };
    (failed == 0).then(|| CStr::from_bytes_until_nul(&said).ok()?.to_str().ok().map(String::from))?
}

/// Who signs the app and which service belongs to it, as named to the build.
#[derive(Debug, PartialEq)]
struct Pins {
    team: String,
    cdhash: String,
}

fn built_with() -> Option<Pins> {
    pins(option_env!("MISTGATE_MAC_TEAM_ID"), option_env!("MISTGATE_MAC_SERVICE_CDHASH"))
}

/// Whether this build asks for the rights at all. Whether it may here and now is looked at when it does (may_ask).
pub fn may_ever_ask() -> bool {
    built_with().is_some()
}

/// Both, and each in its exact form: they become a part of what the signature is held against.
fn pins(team: Option<&str>, cdhash: Option<&str>) -> Option<Pins> {
    let (team, cdhash) = (team?, cdhash?);
    let good = team.len() == 10
        && team.bytes().all(|b| b.is_ascii_uppercase() || b.is_ascii_digit())
        && cdhash.len() == 40
        && cdhash.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f'));
    good.then(|| Pins { team: team.into(), cdhash: cdhash.into() })
}

/// "Developer ID Application" of the team, issued by Apple: the two fields are Apple's marks of such a certificate and of
/// the authority above it.
fn signed_by(team: &str, name: &str) -> String {
    format!(
        "identifier \"{name}\" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists \
         and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = \"{team}\""
    )
}

/// This very service, not only one of the team: an older one with a known hole has the same signature. A program for two
/// kinds of processors has a hash for each and would never meet this: the app is built for one.
fn exactly(pins: &Pins, name: &str) -> String {
    format!("{} and cdhash H\"{}\"", signed_by(&pins.team, name), pins.cdhash)
}

/// A file only: of a process that runs codesign says "invalid" even for Apple's own programs, once a requirement is named.
fn meets(file: &str, requirement: &str) -> bool {
    Command::new("/usr/bin/codesign")
        .args(["--verify", "--strict", &format!("-R={requirement}"), file])
        .env_clear()
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .is_ok_and(|status| status.success())
}

/// What the service's program is told to do.
#[derive(Clone, Copy, Debug)]
pub enum Work {
    Install,
    AllowMe,
    Remove,
    RemoveWithData,
}

impl Work {
    /// The account goes along as a number: the screen may be another person's by the time the password is typed.
    fn words(self, account: u32) -> String {
        match self {
            Work::Install => format!("install -for {account}"),
            Work::AllowMe => format!("allow-console -for {account}"),
            Work::Remove => "uninstall".into(),
            Work::RemoveWithData => "uninstall -erase".into(),
        }
    }

    /// What the system's request tells the person, each work in words of its own: with the same request for all of them
    /// somebody who drives the window could have the data erased by a person who believes it is an update. Who drives it can still
    /// choose a language that the person does not read: this is a help, not a boundary. The page names
    /// only the language. zh, fa and tr were not read by native speakers; the mark before the Persian ones gives their direction.
    fn told(self, lang: &str) -> &'static str {
        let [install, allow, remove, erase] = match lang {
            "ru" => [
                "Mistgate установит или обновит свою фоновую службу.",
                "Mistgate разрешит этой учётной записи пользоваться службой.",
                "Mistgate удалит свою фоновую службу. Подписки и настройки останутся.",
                "Mistgate удалит службу и сотрёт подписки и настройки у всех на этом Mac.",
            ],
            "zh" => [
                "Mistgate 将安装或更新其后台服务。",
                "Mistgate 将允许此账户使用其服务。",
                "Mistgate 将移除其后台服务。订阅和设置会保留。",
                "Mistgate 将移除其服务，并清除此 Mac 上所有用户的订阅和设置。",
            ],
            "fa" => [
                "\u{200f}Mistgate سرویس پس‌زمینهٔ خود را نصب یا به‌روزرسانی می‌کند.",
                "\u{200f}Mistgate به این حساب اجازه می‌دهد از سرویس آن استفاده کند.",
                "\u{200f}Mistgate سرویس پس‌زمینهٔ خود را حذف می‌کند. اشتراک‌ها و تنظیمات باقی می‌مانند.",
                "\u{200f}Mistgate سرویس خود را حذف و اشتراک‌ها و تنظیمات همهٔ کاربران این Mac را پاک می‌کند.",
            ],
            "tr" => [
                "Mistgate arka plan hizmetini yükleyecek veya güncelleyecek.",
                "Mistgate bu hesabın hizmetini kullanmasına izin verecek.",
                "Mistgate arka plan hizmetini kaldıracak. Abonelikler ve ayarlar kalacak.",
                "Mistgate hizmetini kaldıracak ve bu Mac’teki herkesin aboneliklerini ve ayarlarını silecek.",
            ],
            _ => [
                "Mistgate will install or update its background service.",
                "Mistgate will let this account use its service.",
                "Mistgate will remove its background service. Subscriptions and settings will stay.",
                "Mistgate will remove its service and erase subscriptions and settings for everyone on this Mac.",
            ],
        };
        match self {
            Work::Install => install,
            Work::AllowMe => allow,
            Work::Remove => remove,
            Work::RemoveWithData => erase,
        }
    }
}

#[derive(Debug, PartialEq)]
pub enum Outcome {
    Done,
    /// this app may not ask, or not here and now: nobody was asked
    NotAsked,
    /// the person did not give the rights
    Declined,
    /// the exit code of elevate_mac.pl or of the service's program (core/cmd/mistgate-clientd/commands_darwin.go)
    Failed(i32),
    /// no answer that is known
    Unknown,
}

/// Waits for the person and for the end of the work: not for the main thread.
pub fn run(work: Work, lang: &str) -> Outcome {
    static BUSY: AtomicBool = AtomicBool::new(false);
    if BUSY.swap(true, Ordering::SeqCst) {
        return Outcome::NotAsked;
    }
    let account = crate::bridge::own_account();
    let outcome = match built_with().filter(|pins| may_ask(pins, account)) {
        Some(pins) => as_root(execute(), &root_arguments(FOLDER, SERVICE, &exactly(&pins, SERVICE_NAME), &work.words(account)), work.told(lang), INTERACTION_ALLOWED),
        None => Outcome::NotAsked,
    };
    BUSY.store(false, Ordering::SeqCst);
    outcome
}

/// So that a build of ours without a signature asks nobody for a password. It is NOT a protection: a hostile program of the
/// same account can put the genuine app back in its place for this look, or show the system's request itself. The boundary
/// is root's: it looks at the signature and the hash of its own copy and runs nothing else (elevate_mac.pl).
fn may_ask(pins: &Pins, account: u32) -> bool {
    std::env::current_exe().is_ok_and(|exe| exe == Path::new(APP))
        && at_the_screen("/dev/console", account)
        && meets(APP, &signed_by(&pins.team, APP_NAME))
        // root looks at its own copy again; this saves the person a question that ends in a failure
        && meets(SERVICE, &exactly(pins, SERVICE_NAME))
}

/// Whether the account is the one that has the screen: the service is given to that one.
fn at_the_screen(console: &str, account: u32) -> bool {
    account != 0 && std::fs::symlink_metadata(console).is_ok_and(|is| is.uid() == account)
}

/// What root starts first. The tool gets the environment of this process: env leaves nothing of it to perl.
const TOOL: &str = "/usr/bin/env";

/// The arguments of TOOL. No shell sees them, and all of them are fixed when the app is built, but for the number of the
/// account; the script is one of them, so there is no file of it that could be changed.
fn root_arguments(folder: &str, service: &str, requirement: &str, words: &str) -> Vec<String> {
    let fixed = ["-i", "/usr/bin/perl", "-e", AS_ROOT, "--", folder, service, requirement];
    fixed.into_iter().chain(words.split(' ')).map(String::from).collect()
}

/// Looked for when it is needed: an app on a system without it still opens, and asks nobody.
fn execute() -> Option<Execute> {
    if !kernel().is_some_and(|kernel| known(&kernel)) || !strange_names().is_empty() {
        return None;
    }
    function(c"AuthorizationExecuteWithPrivileges").map(|found| unsafe { std::mem::transmute::<*mut c_void, Execute>(found) })
}

fn function(name: &CStr) -> Option<*mut c_void> {
    const ANYWHERE: *mut c_void = -2isize as *mut c_void; // RTLD_DEFAULT
    let found = unsafe { dlsym(ANYWHERE, name.as_ptr()) };
    (!found.is_null()).then_some(found)
}

/// One question and one piece of work: the right goes with this, whatever the way out.
struct Right(Authorization);

impl Drop for Right {
    fn drop(&mut self) {
        unsafe { AuthorizationFree(self.0, DESTROY_RIGHTS) };
    }
}

fn as_root(execute: Option<Execute>, arguments: &[String], told: &str, interaction: u32) -> Outcome {
    let Some(execute) = execute else {
        return Outcome::NotAsked;
    };
    let tool = CString::new(TOOL).unwrap();
    let Ok(arguments) = arguments.iter().map(|one| CString::new(one.as_str())).collect::<Result<Vec<_>, _>>() else {
        return Outcome::NotAsked;
    };
    let mut pointers: Vec<_> = arguments.iter().map(|one| one.as_ptr()).collect();
    pointers.push(std::ptr::null());

    let mut made = std::ptr::null();
    if unsafe { AuthorizationCreate(std::ptr::null(), std::ptr::null(), 0, &mut made) } != 0 {
        return Outcome::NotAsked;
    }
    let right = Right(made);
    let wanted = Item { name: RIGHT.as_ptr(), length: TOOL.len(), value: tool.as_ptr().cast(), flags: 0 };
    let shown = Item { name: PROMPT.as_ptr(), length: told.len(), value: told.as_ptr().cast(), flags: 0 };
    let (wanted, shown) = (Items { count: 1, items: &wanted }, Items { count: 1, items: &shown });
    match unsafe { AuthorizationCopyRights(right.0, &wanted, &shown, EXTEND_RIGHTS | interaction, std::ptr::null_mut()) } {
        0 => {}
        DENIED | CANCELED => return Outcome::Declined,
        NOBODY_TO_ASK => return Outcome::NotAsked,
        _ => return Outcome::Unknown,
    }
    let mut answer = std::ptr::null_mut();
    if unsafe { execute(right.0, tool.as_ptr(), 0, pointers.as_ptr(), &mut answer) } != 0 || answer.is_null() {
        return Outcome::Unknown;
    }
    let mut said = [0u8; 64]; // more than the one line can have
    let length = unsafe { fread(said.as_mut_ptr().cast(), 1, said.len(), answer) }; // to its end
    unsafe { fclose(answer) };
    outcome_of(&said[..length], exit_code)
}

/// The exit code of a process that this one has started and that has ended by itself.
fn exit_code(pid: i32) -> Option<i32> {
    let mut status = 0;
    loop {
        let ended = unsafe { waitpid(pid, &mut status, 0) };
        if ended == pid {
            return (status & 0x7f == 0).then_some(status >> 8 & 0xff);
        } else if ended != -1 || std::io::Error::last_os_error().kind() != std::io::ErrorKind::Interrupted {
            return None;
        }
    }
}

/// Only the one whole line, and only when the process it names has ended with the same code.
fn outcome_of(said: &[u8], exit_code: impl Fn(i32) -> Option<i32>) -> Outcome {
    let numbers = std::str::from_utf8(said).ok().and_then(|said| said.strip_prefix("mistgate ")?.strip_suffix('\n')?.split_once(' '));
    let Some((Ok(pid), Ok(code))) = numbers.map(|(pid, code)| (pid.parse::<i32>(), code.parse::<i32>())) else {
        return Outcome::Unknown;
    };
    if pid <= 1 || format!("mistgate {pid} {code}\n").as_bytes() != said || exit_code(pid) != Some(code) {
        return Outcome::Unknown;
    }
    match code {
        0 => Outcome::Done,
        1..=255 => Outcome::Failed(code),
        _ => Outcome::Unknown,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const HASH: &str = "0123456789abcdef0123456789abcdef01234567";

    #[test]
    fn a_build_without_both_names_in_their_form_has_none() {
        assert!(pins(Some("ABCDE12345"), Some(HASH)).is_some());
        let teams = [None, Some(""), Some("ABCDE1234"), Some("ABCDE123456"), Some("abcde12345"), Some("ABCDE 2345"), Some("ABCDE1234\""), Some("ABCDÉ1234")];
        for team in teams {
            assert_eq!(pins(team, Some(HASH)), None, "{team:?}");
        }
        let upper = HASH.to_uppercase();
        for hash in [None, Some(""), Some(&HASH[1..]), Some(upper.as_str()), Some("0123456789abcdef0123456789abcdef0123456\"")] {
            assert_eq!(pins(Some("ABCDE12345"), hash), None, "{hash:?}");
        }
    }

    #[test]
    fn this_build_asks_nobody() {
        assert!(!may_ever_ask());
        for work in [Work::Install, Work::AllowMe, Work::Remove, Work::RemoveWithData] {
            assert_eq!(run(work, "en"), Outcome::NotAsked);
        }
        // not in its place and not signed by the team: the names alone are not enough
        assert!(!may_ask(&pins(Some("ABCDE12345"), Some(HASH)).unwrap(), crate::bridge::own_account()));
    }

    /// By the request alone a person has to know what it is for: no two are the same.
    #[test]
    fn each_work_has_a_request_of_its_own_in_each_language() {
        let mut all = std::collections::HashSet::new();
        for (lang, subscriptions) in [("en", "ubscriptions"), ("ru", "одписки"), ("zh", "订阅"), ("fa", "اشتراک"), ("tr", "bonelik")] {
            let told = [Work::Install, Work::AllowMe, Work::Remove, Work::RemoveWithData].map(|work| work.told(lang));
            assert_eq!(told.map(|told| told.contains(subscriptions)), [false, false, true, true], "{lang}");
            assert!(told.iter().all(|told| told.trim_start_matches('\u{200f}').starts_with("Mistgate ") && all.insert(*told)), "{lang}");
        }
        assert_eq!(Work::Remove.told("anything else\0"), Work::Remove.told("en"));
    }

    #[test]
    fn root_is_told_who_asks() {
        assert_eq!([Work::Install, Work::AllowMe, Work::Remove, Work::RemoveWithData].map(|work| work.words(501)), ["install -for 501", "allow-console -for 501", "uninstall", "uninstall -erase"]);
    }

    #[test]
    fn only_a_known_answer_is_one() {
        let ended = |pid: i32| (pid == 4242).then_some(0);
        assert_eq!(outcome_of(b"mistgate 4242 0\n", ended), Outcome::Done);
        assert_eq!(outcome_of(b"mistgate 4242 71\n", |_| Some(71)), Outcome::Failed(71));
        for said in [
            "", "\n", "0\n", "mistgate 4242 0", "mistgate 4242\n", "mistgate 4242 \n", "mistgate  0\n", "mistgate 4242 +0\n", "mistgate 4242 00\n", "mistgate 4242 0 \n",
            "mistgate 4242 0\n\n", "mistgate 4242 0\nmistgate 4242 0\n", "x\nmistgate 4242 0\n", "mistgate 4242 0\r\n", "Mistgate 4242 0\n", "mistgate 4242 done\n",
            "mistgate 4243 0\n", "mistgate -1 0\n", "mistgate 0 0\n",
        ] {
            assert_eq!(outcome_of(said.as_bytes(), ended), Outcome::Unknown, "{said:?}");
        }
        assert_eq!(outcome_of(b"mistgate 4242 0\n", |_| Some(1)), Outcome::Unknown, "it has ended with another code");
        assert_eq!(outcome_of(b"mistgate 4242 0\n", |_| None), Outcome::Unknown, "it was killed");
        assert_eq!(outcome_of(b"mistgate 4242 256\n", |_| Some(256)), Outcome::Unknown);
        assert_eq!(outcome_of(b"mistgate -1 0\n", |_| Some(0)), Outcome::Unknown, "-1 is any process");
    }

    #[test]
    #[allow(clippy::zombie_processes)] // it is waited for by its number
    fn the_exit_code_is_that_of_the_process() {
        let start = |line: &str| Command::new("/bin/sh").args(["-c", line]).spawn().unwrap().id() as i32;
        assert_eq!(exit_code(start("exit 12")), Some(12));
        assert_eq!(exit_code(start("kill -9 $$")), None);
        assert_eq!(exit_code(1), None, "not started from here");
    }

    #[test]
    fn a_system_without_the_function_asks_nobody() {
        assert!(function(c"AuthorizationExecuteWithPrivileges").is_some());
        assert!(function(c"AuthorizationExecuteWithNothing").is_none());
        assert_eq!(as_root(None, &[], "told", 0), Outcome::NotAsked);
    }

    #[test]
    fn nobody_is_asked_on_a_system_that_was_not_looked_at() {
        for kernel in ["22.1.0", "23.6.0", "24.0.0", "25.5.0"] {
            assert!(known(kernel), "{kernel}");
        }
        for kernel in ["", "2", "25", "21.6.0", "26.0.0", "27.0.0", "240.0.0", "2.5.0", " 25.0.0"] {
            assert!(!known(kernel), "{kernel}");
        }
        for (kernel, is) in [("25.5.0", false), ("21.6.0", false), ("26.0.0", true), ("100.0.0", true), ("", false), ("x.1", false)] {
            assert_eq!(newer(kernel), is, "{kernel}");
        }
        assert!(kernel().unwrap().split('.').all(|part| part.parse::<u32>().is_ok()));
    }

    /// Without the flag nobody is shown anything, and without a person nothing is given.
    #[test]
    fn nothing_is_run_without_the_right() {
        extern "C" fn run(_: Authorization, _: *const c_char, _: u32, _: *const *const c_char, _: *mut *mut c_void) -> Status {
            panic!("it was run");
        }
        assert_eq!(as_root(Some(run), &["-i".into()], "told", 0), Outcome::NotAsked);
    }

    #[test]
    fn the_screen_is_the_persons() {
        let dir = std::env::temp_dir();
        let own = std::fs::metadata(&dir).unwrap().uid();
        assert!(at_the_screen(dir.to_str().unwrap(), own));
        assert!(!at_the_screen(dir.to_str().unwrap(), own + 1));
        assert!(!at_the_screen("/", 0)); // root has it at the login window
        assert!(!at_the_screen("/no/such", own));
    }

    #[test]
    fn a_program_of_others_does_not_meet_it() {
        let own = std::env::current_exe().unwrap(); // signed by the linker alone
        for file in [own.to_str().unwrap(), "/bin/ls"] { // Apple's own
            assert!(!meets(file, &signed_by("ABCDE12345", APP_NAME)), "{file}");
        }
        assert!(meets("/bin/ls", "anchor apple and identifier \"com.apple.ls\"")); // it does look
        assert!(!meets("/no/such", "anchor apple"));
    }

    /// CI names a program that a developer known to Apple has signed: the requirement itself is right, and it is the team,
    /// the name and the very code that make the difference.
    #[test]
    #[ignore = "needs MISTGATE_SIGNED: a file, its team, its name and its cdhash"]
    fn a_developers_signature_is_told_from_anothers() {
        let signed = std::env::var("MISTGATE_SIGNED").unwrap();
        let [file, team, name, cdhash] = signed.split('|').collect::<Vec<_>>().try_into().unwrap();
        assert!(meets(file, &signed_by(team, name)));
        assert!(meets(file, &exactly(&pins(Some(team), Some(cdhash)).unwrap(), name)));
        assert!(!meets(file, &signed_by("ABCDE12345", name)), "another team");
        assert!(!meets(file, &signed_by(team, SERVICE_NAME)), "another program of the team");
        assert!(!meets(file, &exactly(&pins(Some(team), Some(HASH)).unwrap(), name)), "another version of it");
    }

    /// The folder, the program, what its signature has to meet and the words, as CI names them.
    fn given() -> Vec<String> {
        let given = std::env::var("MISTGATE_ROOT_WORK").unwrap();
        let [folder, service, requirement, words] = given.split('|').collect::<Vec<_>>().try_into().unwrap();
        root_arguments(folder, service, requirement, words)
    }

    /// CI writes down what root starts, with a NUL after each part.
    #[test]
    #[ignore = "for .github/macos-elevate.sh"]
    fn write_what_root_starts() {
        let parts: String = std::iter::once(TOOL.to_string()).chain(given()).map(|part| part + "\0").collect();
        std::fs::write(std::env::var("MISTGATE_ROOT_TO").unwrap(), parts).unwrap();
    }

    /// The whole way from here to root, on a machine whose rules CI has changed to give the right without a question.
    #[test]
    #[ignore = "for .github/macos-elevate.sh"]
    fn root_through_the_system() {
        let given = given();
        assert!(strange_names().contains(&"MISTGATE_ROOT_WORK".to_string()) && !strange_names().iter().any(|name| name.contains('|')), "{:?}", strange_names());
        assert!(execute().is_none(), "the environment is that of whoever started it");
        let home = std::env::var_os("HOME").unwrap();
        keep_own_environment(); // no other test runs beside this one
        assert_eq!(std::env::var_os("HOME").unwrap(), home);
        assert_eq!(strange_names(), [""; 0]);
        println!("the answer: {:?}", as_root(execute(), &given, "told", 0));
    }
}
