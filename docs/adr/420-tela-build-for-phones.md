# ADR-420: `tela build`, `run` and `dev` for phones

- **Date:** 2026-12-25
- **Status:** Accepted by the owner, for the experimental systems of ADR-393

## Decision

`-android` and `-ios` of `tela build`, `tela run` and `tela dev`, beside `-web`. `build` writes an `.apk` or an `.ipa`, `run` installs it on a phone by cable, opens it and shows its log, and `dev` does it again on each save.

- **Tela never handles an Apple account:** it asks for no Apple ID or password and signs in nowhere. An `.ipa` is signed with a key and a provisioning profile that the user gives, or by a command of theirs (`-sign-cmd`, ADR-295), else it stays unsigned and says so.
- An `.apk` is signed with a debug key that Tela makes on each computer, or with the user's.
- `tela dev` reinstalls the app and gives it back its state. Drawing on the computer and sending the picture was the alternative: quicker, but it tries neither the phone's GPU nor its camera or sound.
- The ID, the name, the icon and the permissions come from `tela.App` and its `Services`.
- Tela writes the package, its manifest and its signature itself, and has the Java shim compiled: no JDK and no Android SDK. It needs Go 1.28 and LLVM's lld, and to install on a phone `adb`, or for an iPhone the `usbmuxd` service, which Tela talks to itself. The user opens the app on an iPhone, which installs nothing over an app that is open: `tela dev` has it end first.

## Why

A phone was only reachable through two scripts of the repository. Signing in to Apple as other tools do is not a public interface, and would put a password in Tela's hands.

## Changes

`cmd/tela`, and `internal/platform/{android,uikit}/build.sh`, which go when their system is done. Store packages (AAB, App Store) come later. No public API.
