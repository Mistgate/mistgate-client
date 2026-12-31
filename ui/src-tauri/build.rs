fn main() {
    // a window with a team asks for an administrator's rights: it is built only where its signature is looked at afterwards
    for name in ["MISTGATE_MAC_TEAM_ID", "MISTGATE_MAC_SERVICE_CDHASH", "MISTGATE_BUNDLE_CHECKS"] {
        println!("cargo:rerun-if-env-changed={name}");
    }
    let given = |name| std::env::var_os(name).is_some();
    let mac = std::env::var("CARGO_CFG_TARGET_OS").is_ok_and(|os| os == "macos");
    if mac && (given("MISTGATE_MAC_TEAM_ID") || given("MISTGATE_MAC_SERVICE_CDHASH")) && !given("MISTGATE_BUNDLE_CHECKS") {
        panic!("a build with a team goes through `pnpm bundle`, which looks at its signature (tools/check-mac-signature.mjs)");
    }
    tauri_build::build()
}
