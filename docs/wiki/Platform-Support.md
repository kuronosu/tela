# Platform Support

What works on each system. The API is the same everywhere: where a system
cannot do something, the call returns an error that wraps `ErrUnsupported`, or a
window ignores the request, and the app goes on.

- **Yes**: it works, with no more than the app has to do anywhere.
- **Partly**: it works with a condition, which is in the notes under the table.
- **No**: the system does not have it, or Tela has no code for it there yet.

macOS means 13 or later. It is tested on real Macs in CI, but nobody has used
Tela by hand on one yet.

Android and iPhone are experimental and have a page of their own, with what works
there: [Phones](Phones).

## Drawing and input

| | Linux, Wayland | Linux, X11 | Windows | macOS | Browser |
|---|---|---|---|---|---|
| Drawing on the CPU | Yes | Yes | Yes | Yes | Yes |
| Drawing on the GPU | Partly | Partly | Partly | No | Partly |
| Frames from another renderer, [without a copy](Hooks#external-textures-usetexture) | Partly | Partly | Partly | No | No |
| Mouse, touchpad, keyboard | Yes | Yes | Yes | Yes | Yes |
| [Lock of the mouse](Events#games-and-cameras) | Yes | Yes | Yes | Yes | Yes |
| [Gamepads](Events#gamepads) | Yes | Yes | Partly | Yes | Partly |
| [Touch](Events#fingers) | Yes | Yes | Yes | No | Yes |
| Input methods (Japanese, Chinese...) | Yes | Yes | Yes | Yes | Yes |
| Clipboard: text, HTML, images, files | Yes | Yes | Yes | Yes | Partly |
| Dropping files and data on the app | Yes | Yes | Yes | Yes | Yes |
| Dragging data out of an element | Yes | Yes | Yes | Yes | Partly |
| [Screen readers](Accessibility) | Yes | Yes | Yes | Yes | Yes |
| Following dark mode, reduced motion and contrast | Yes | Yes | Yes | Yes | Yes |
| Following the system's text size | Yes | Yes | Yes | No | Yes |

- **Drawing on the GPU:** on Linux and Windows it is Vulkan, on amd64 and arm64;
  the build tag `telacpu` [leaves it out](CLI#without-the-gpu). A browser needs WebGPU, which it gives to pages over `https` or
  `localhost`. Without a GPU the CPU draws the same picture. On Wayland, windows use
  explicit synchronization where the compositor has it.
- **Frames from another renderer:** the same. Without a GPU, and on
  macOS, the frame is copied. A browser takes images and video frames only.
- **Lock of the mouse:** on Wayland the compositor decides whether it gives it. The
  motion has no acceleration on Linux and Windows; on macOS and in some browsers
  it has the system's.
- **Gamepads:** new, and tried only with simulated ones on every system. On Windows
  those that work as an Xbox one, four at most, the DualShock 4, the DualSense and
  the Switch Pro Controller; others need something like Steam Input. In a browser those that it knows, from the first
  button that the user presses, on pages over `https`.
- **Touch:** new on Linux and Windows, and not yet tried on a real touch screen.
  X11 needs XInput 2.2 (2012). Outside a browser a pen moves the pointer, as a
  mouse. On Windows a field that a finger or a pen focuses opens the touch
  keyboard, which may cover it.
- **Clipboard in a browser:** the browser decides which types a page may read,
  and may ask the user.
- **Dragging out:** in a browser, inside the app a drag carries everything. Other
  tabs, pages and programs get its text, HTML, links and types of your own that are
  text, and a file, one at a time and up to 32 MB, where the browser can (Chromium's
  only). What a finger or a pen drags stays in the page.

## Windows

| | Linux, Wayland | Linux, X11 | Windows | macOS | Browser |
|---|---|---|---|---|---|
| [Several windows](Windows-and-Desktop#several-windows) | Yes | Yes | Yes | Yes | Partly |
| [Custom title bars](Windows-and-Desktop#custom-title-bars) | Yes | Yes | Yes | Yes | Partly |
| Fullscreen | Yes | Yes | Yes | Yes | Yes |
| Setting and restoring the position | Partly | Yes | Yes | Yes | Partly |
| Always on top | No | Yes | Yes | Yes | No |
| Transparent windows | Yes | Partly | Yes | Yes | No |
| Material behind the window (Mica, vibrancy, blur) | Partly | Partly | Partly | Yes | No |
| Icon of the window | Partly | Yes | Yes | No | No |
| Holding a logout, or the closing of a tab, with unsaved changes | Partly | Partly | Yes | Yes | Yes |

- **In a browser** the page is the main window. The others are boxes inside it,
  which have a position and may have a title bar of the app's.
- **Position on Wayland:** an app cannot place its windows. The compositor puts
  them back where they were if it has session restore.
- **Transparent windows on X11** need a compositor running.
- **Hyprland** does not tell an app whether its window is maximized. On Wayland
  `State().Maximized` is true for a window that asked and grew, not for one that the
  user maximized with the keys. On X11 a title bar of the app's does not move the
  window, nor do its edges resize it.
- **Material:** Windows 11 22H2; on Wayland a compositor that offers background
  blur, and on X11 KWin, both for transparent windows.
- **Icon:** on Wayland a compositor may only use the one of the app's desktop
  entry. On macOS the icon is the application's, in the Dock.
- **Unsaved changes** (`tela.UseUnsavedChanges`): on Linux GNOME holds a logout,
  and other desktops may not. On macOS a logout asks the app, as Quit does
  (`tela.UseQuitRequest`). The app's own question when a window closes
  (`tela.UseCloseRequest`) works on every desktop.

## Desktop services

Wayland and X11 are the same here, except where a note says so.

| | Linux | Windows | macOS | Browser |
|---|---|---|---|---|
| [File dialogs](Windows-and-Desktop#dialogs) | Partly | Yes | Yes | Yes |
| [Message boxes](Windows-and-Desktop#message-boxes) | Yes | Yes | Yes | Yes |
| [Notifications](Windows-and-Desktop#notifications) | Yes | Yes | Partly | Partly |
| [A notification clicked after the app exited](Windows-and-Desktop#a-click-after-the-app-ended) | Partly | Yes | Yes | Partly |
| [Tray icon](Windows-and-Desktop#the-tray) | Partly | Yes | Yes | No |
| [Native menus](Desktop-Integration#native-menus) | No | Yes | Yes | No |
| [Global shortcuts](Desktop-Integration#global-shortcuts) | Partly | Yes | Yes | No |
| [One running instance](Desktop-Integration#one-instance-and-launches) | Yes | Yes | Yes | No |
| [Links and file types](Desktop-Integration#links-and-file-types) | Yes | Yes | Partly | No |
| [Secrets](Desktop-Integration#secrets) | Partly | Yes | Yes | No |
| [Trash](Desktop-Integration#the-trash) | Yes | Yes | Yes | No |
| [Start at login](Desktop-Integration#start-at-login-tasks-and-recent-documents) | Yes | Partly | Partly | No |
| Tasks in the icon's menu, recent documents | Partly | Yes | Yes | No |
| [Printing](Windows-and-Desktop#printing-and-pdf) | Partly | Yes | Yes | Yes |
| [Sharing](Windows-and-Desktop#sharing) | No | Yes | Yes | Partly |
| [Keeping the screen on](Windows-and-Desktop#keeping-the-screen-on) | Yes | Yes | Yes | Yes |
| [Whether there is a network](Windows-and-Desktop#whether-there-is-a-network) | Yes | Yes | Yes | Yes |
| [A number on the icon](Windows-and-Desktop#a-number-on-the-apps-icon) | Partly | Yes | Yes | Partly |
| [Location](Desktop-Integration#location) | Partly | Yes | Partly | Yes |
| [Settings, files and logs](Windows-and-Desktop#settings) | Yes | Yes | Yes | Yes |

- **Linux** gets most of these from the XDG Desktop Portal and D-Bus. A minimal
  session or a container may lack them, and then the call returns
  `ErrUnsupported`. File dialogs and printing need a portal backend, such as
  `xdg-desktop-portal-gtk`; the tray needs an extension on GNOME; secrets need
  GNOME Keyring or KWallet; location needs GeoClue; shortcuts on Wayland are
  bound by the portal, which asks the user, and Hyprland assigns no keys; the
  number on the icon shows in KDE's task bar and in some docks. The tasks, and
  shortcuts on Wayland, need the desktop entry that `desktop.RegisterApp` writes. A
  notification outlives the app only when the app is installed and gave it an `Open`
  and no `OnClose`, and outside a flatpak needs xdg-desktop-portal 1.19.
- **macOS**: notifications, links, file types and starting at login need the app
  in a bundle, which `tela run` and `tela build` make. Location needs
  `Services.Location` in the app too.
- **Windows**: an MSIX package cannot turn on its own start at login. Sharing, and
  notifications that outlive the app, need Windows 10 1809.
- **Browser**: files are in the browser's storage. What needs permission asks the
  user, and location needs `https`. A notification has buttons, and outlives the
  page, only in a site of `tela build -web -offline`. Sharing and the number on the
  icon depend on the browser, and the number on the page being installed as an app.

## Sound, video and camera

| | Linux | Windows | macOS | Browser |
|---|---|---|---|---|
| [Playing sound](Audio): WAV, FLAC, MP3, Vorbis, Opus | Yes | Yes | Yes | Yes |
| AAC | Partly | Yes | Partly | Partly |
| Recording | Yes | Yes | Yes | Yes |
| Media keys and "now playing" | Yes | Yes | Yes | Yes |
| Shuffle and repeat in "now playing" | Yes | Yes | Yes | No |
| [Video](Video): VP8, VP9, AV1 | Partly | Partly | Partly | Partly |
| H.264, HEVC | Partly | Partly | Partly | Partly |
| [Camera](Camera) | Yes | Yes | Partly | Yes |

- **On Linux** the camera needs a `/dev/video*` that the user may open, as those of USB
  have, or PipeWire with its plugin for libcamera, as some laptops' do. In a Flatpak its
  portal asks the user. VP8, VP9, AV1, AAC, H.264 and HEVC play
  with the [`ffmpeg` program](Video#on-linux), 4.4 or later, if it is installed.
- **On Windows** the privacy settings may keep the camera from an app. VP8, VP9 and AV1
  need the free "VP9 Video Extensions" and "AV1 Video Extension" of the Microsoft Store,
  which many PCs already have, and HEVC its "HEVC Video Extensions". An N edition needs
  its Media Feature Pack for the camera, AAC and H.264.
- **On macOS** VP9 plays from version 11 on, on Apple silicon and on many Macs with
  Intel, AV1 only on a Mac with hardware for it (M3 or later), and VP8 does not. The
  camera was never tried on a Mac: the code is written from Apple's documentation.
- **In a browser** sound starts after the user clicks or presses a key, the
  microphone and the camera need `https`, and video needs `https` or localhost. AAC,
  H.264 and HEVC play where the browser has a decoder for them.
- **[`tela build -codecs`](Video#telas-decoders)** puts Tela's own decoders of VP8, VP9
  and AV1 in the program, for where the platform has none.

## Shipping

| | Linux | Windows | macOS | Browser |
|---|---|---|---|---|
| `tela package` writes | AppImage, deb, flatpak | zip, MSIX | app, dmg | a zip to upload, or a server |
| [Updating itself](Updates) | AppImage | zip | app | on the next visit |
| Building from another system | Yes | Yes | Partly | Yes |

- **Building from another system:** everything but the `.flatpak` bundle, which
  needs `flatpak-builder`, and the `.dmg`, which needs a Mac.

## See also

- [Windows and Desktop](Windows-and-Desktop#when-a-service-is-missing): what to
  offer when a service is missing.
- [Web Apps](Web-Apps#desktop-and-browser): what changes for an app in a browser.
- [Known limitations](https://github.com/kuronosu/tela/blob/main/docs/LIMITATIONS.md):
  the small gaps.
