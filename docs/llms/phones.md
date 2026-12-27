# Recipe: phones

Questions: how to run, build and sign an app for Android or an iPhone; the dev loop on a phone.

The same package runs there without changes; every part of it is experimental. For the screen, see the safe area in recipe styling, and `pointer-coarse:` for targets that a finger can hit.

**On an Android phone** (experimental). `tela run -android ./myapp` builds the app, installs it on the phone connected by cable (USB debugging on) or on the emulator, opens it and shows its log, crashes included, until it ends or Ctrl+C; `-device` chooses among several. `tela build -android ./myapp` writes `<Name>.apk`, for a phone (arm64; `GOARCH=amd64` for an emulator). The ID, the name, the icon and the permissions come from `tela.App` (`AppID` without hyphens, `Services`). It needs `adb` to run, LLVM's `ld.lld`, and no JDK, Android SDK or C compiler; Go 1.28 is downloaded if yours is older. Without `-key` (a PEM file with a private key and its certificate) a debug key of this computer signs it: keep one key for an app that you give to others, since a phone updates an app only with the key that signed it.

**On an iPhone** (experimental). `tela run -ios -key dev.pem ./myapp` builds the app, from any system and without Xcode, signs it, installs it on the iPhone connected by cable (developer mode on) and shows its log once you open it. `dev.pem` is the private key of your development certificate; the provisioning profile comes from the phone, or from `-profile`. Tela asks for no Apple account: make the certificate and the profile in Apple's developer site, with Xcode or with a tool of yours, or sign with `-sign-cmd`. A profile is for one app ID: pass `-id` when it is not the app's. `tela build -ios` writes `<Name>.ipa`, unsigned without a key. The texts of `Services` are what iOS shows when it asks for the camera and the like. It needs LLVM's `ld64.lld`.

**The dev loop on a phone** (experimental). `tela dev -android ./myapp` and `tela dev -ios -key dev.pem ./myapp` take the flags of `tela run` and install each good build over the one before, with the state kept, about two seconds after a save in the emulator. Android opens the app again; on an iPhone the user does. A build that fails is shown over the app, and a panic when the app opens again (Android opens it by itself); the log is in the terminal. An app that the user closes and opens again starts afresh. `--preview`, `--devtools` and `--debug` are the desktop's.

Video and sound play with the phone's decoders; an iPhone has none of VP8. `-codecs` adds Tela's (recipe video).
