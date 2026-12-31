//! The rights of an administrator on a Mac. Only an app with the signature of the developer it was built for asks for them:
//! the team and the service's own code are named when the app is built, and without them, or at any doubt, nobody is asked.
//! What root then runs is elevate_mac.pl, which is a part of the window, with one of a few fixed commands.
//!
//! Nothing in the window calls it yet.
#![allow(dead_code)]
use std::os::unix::fs::MetadataExt;
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};

const APP: &str = "/Applications/Mistgate.app/Contents/MacOS/mistgate";
const SERVICE: &str = "/Applications/Mistgate.app/Contents/Resources/mistgate-clientd";
const FOLDER: &str = "/Library/Mistgate";
const APP_NAME: &str = "net.mistgate.client";
const SERVICE_NAME: &str = "net.mistgate.clientd";
const AS_ROOT: &str = include_str!("elevate_mac.pl");
const USER_CANCELED: i32 = -128;

/// The text is an argument, not a part of the script: there is nothing to escape. The answer is a number alone.
const ASK: &str = "on run a
try
do shell script (item 1 of a) with administrator privileges
return \"0\"
on error m number n
return n as text
end try
end run";

/// Who signs the app and which service belongs to it, as named to the build.
#[derive(Debug, PartialEq)]
struct Pins {
    team: String,
    cdhash: String,
}

fn built_with() -> Option<Pins> {
    pins(option_env!("MISTGATE_MAC_TEAM_ID"), option_env!("MISTGATE_MAC_SERVICE_CDHASH"))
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
fn service_requirement(pins: &Pins) -> String {
    format!("{} and cdhash H\"{}\"", signed_by(&pins.team, SERVICE_NAME), pins.cdhash)
}

/// `what` is a file, or "+" and the number of a process.
fn meets(what: &str, requirement: &str) -> bool {
    Command::new("/usr/bin/codesign")
        .args(["--verify", "--strict", &format!("-R={requirement}"), what])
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
    fn words(self) -> &'static str {
        match self {
            Work::Install => "install",
            Work::AllowMe => "allow-console",
            Work::Remove => "uninstall",
            Work::RemoveWithData => "uninstall -erase",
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
pub fn run(work: Work) -> Outcome {
    static BUSY: AtomicBool = AtomicBool::new(false);
    if BUSY.swap(true, Ordering::SeqCst) {
        return Outcome::NotAsked;
    }
    let outcome = match built_with().filter(may_ask) {
        Some(pins) => ask(ASK, &root_command(FOLDER, SERVICE, &service_requirement(&pins), work.words())),
        None => Outcome::NotAsked,
    };
    BUSY.store(false, Ordering::SeqCst);
    outcome
}

fn may_ask(pins: &Pins) -> bool {
    std::env::current_exe().is_ok_and(|exe| exe == Path::new(APP))
        && at_the_screen("/dev/console", crate::bridge::own_account())
        // the running app itself: one that was replaced on the disk meanwhile is refused too, until it is started again
        && meets(&format!("+{}", std::process::id()), &signed_by(&pins.team, APP_NAME))
        // root looks at its own copy again; this saves the person a question that ends in a failure
        && meets(SERVICE, &service_requirement(pins))
}

/// Whether the account is the one that has the screen: the service is given to that one.
fn at_the_screen(console: &str, account: u32) -> bool {
    account != 0 && std::fs::symlink_metadata(console).is_ok_and(|is| is.uid() == account)
}

/// The one line for root's shell. All of it is fixed when the app is built.
fn root_command(folder: &str, service: &str, requirement: &str, words: &str) -> String {
    debug_assert!(![AS_ROOT, folder, service, requirement].iter().any(|part| part.contains('\'')));
    format!("/usr/bin/env -i /usr/bin/perl -e '{AS_ROOT}' -- '{folder}' '{service}' '{requirement}' {words}")
}

fn ask(script: &str, command: &str) -> Outcome {
    let said = Command::new("/usr/bin/osascript").args(["-e", script, command]).env_clear().current_dir("/").stdin(Stdio::null()).stderr(Stdio::null()).output();
    match said {
        Ok(said) if said.status.success() => outcome_of(&said.stdout),
        _ => Outcome::Unknown,
    }
}

/// Only the exact "0" is a success.
fn outcome_of(said: &[u8]) -> Outcome {
    let said = String::from_utf8_lossy(said);
    let said = said.strip_suffix('\n').unwrap_or(&said);
    match said.parse() {
        Ok(code) if format!("{code}") != said => Outcome::Unknown, // "+0", "00"
        Ok(0) => Outcome::Done,
        Ok(USER_CANCELED) => Outcome::Declined,
        Ok(code @ 1..=255) => Outcome::Failed(code),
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
        assert_eq!(built_with(), None);
        for work in [Work::Install, Work::AllowMe, Work::Remove, Work::RemoveWithData] {
            assert_eq!(run(work), Outcome::NotAsked);
        }
        // not in its place and not signed by the team: the names alone are not enough
        assert!(!may_ask(&pins(Some("ABCDE12345"), Some(HASH)).unwrap()));
    }

    #[test]
    fn only_a_known_answer_is_one() {
        for (said, want) in [
            ("0\n", Outcome::Done),
            ("0", Outcome::Done),
            ("-128\n", Outcome::Declined),
            ("71\n", Outcome::Failed(71)),
            ("", Outcome::Unknown),
            ("\n", Outcome::Unknown),
            ("+0\n", Outcome::Unknown),
            ("00\n", Outcome::Unknown),
            ("0\n0\n", Outcome::Unknown),
            ("-60007\n", Outcome::Unknown),
            ("1.0E+3\n", Outcome::Unknown),
            ("ok\n", Outcome::Unknown),
        ] {
            assert_eq!(outcome_of(said.as_bytes()), want, "{said:?}");
        }
    }

    /// The same way as for root, without the rights: the code of the command comes back, whatever it is.
    #[test]
    fn the_code_of_the_command_comes_back() {
        let plain = ASK.replace(" with administrator privileges", "");
        assert_ne!(plain, ASK);
        for (command, want) in [("true", Outcome::Done), ("exit 12", Outcome::Failed(12)), ("echo -128; exit 71", Outcome::Failed(71)), ("echo 0; exit 1", Outcome::Failed(1))] {
            assert_eq!(ask(&plain, command), want, "{command}");
        }
        let canceled = plain.replace("do shell script (item 1 of a)", "error number -128");
        assert_eq!(ask(&canceled, ""), Outcome::Declined);
        assert_eq!(ask("no script", ""), Outcome::Unknown);
        // the script itself, as the shell hands it over: an account that is not root gets no further than the folder
        assert_eq!(ask(&plain, &root_command("/private/tmp/mistgate-none", SERVICE, "never", "install")), Outcome::Failed(70));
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
        let process = format!("+{}", std::process::id());
        assert!(!meets(&process, &signed_by("ABCDE12345", APP_NAME)));
        assert!(meets(&process, "! anchor apple"), "a process cannot be looked at");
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
        assert!(meets(file, &format!("{} and cdhash H\"{cdhash}\"", signed_by(team, name))));
        assert!(!meets(file, &signed_by("ABCDE12345", name)), "another team");
        assert!(!meets(file, &signed_by(team, SERVICE_NAME)), "another program of the team");
        assert!(!meets(file, &format!("{} and cdhash H\"{HASH}\"", signed_by(team, name))), "another version of it");
    }

    /// CI writes down the line for root's shell with its own folder, program and signature.
    #[test]
    #[ignore = "for .github/macos-elevate.sh"]
    fn print_the_root_command() {
        let given = std::env::var("MISTGATE_ROOT_COMMAND").unwrap();
        let [folder, service, requirement, words, to] = given.split('|').collect::<Vec<_>>().try_into().unwrap();
        std::fs::write(to, root_command(folder, service, requirement, words)).unwrap();
    }
}
