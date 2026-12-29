<p align="center">
  <img src="assets/logo.png" alt="" width="110">
</p>

<h1 align="center">pee2pee</h1>

<p align="center">
  <strong>Send files, folders and text straight to another device. No account, no terminal.</strong>
</p>

<p align="center">
  <a href="https://github.com/envermeister/pee2pee/releases/latest"><img src="https://img.shields.io/github/v/release/envermeister/pee2pee?label=release&color=e8bc01" alt="Latest release"></a>
  <a href="https://github.com/envermeister/pee2pee/actions/workflows/release.yml"><img src="https://github.com/envermeister/pee2pee/actions/workflows/release.yml/badge.svg" alt="Build"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT license"></a>
</p>

<p align="center">
  <img src="docs/walkthrough.gif" alt="Walkthrough: a folder is dropped, the code is entered on the other device, the transfer flows and the toilet is flushed" width="800">
</p>

pee2pee is a small native app around [croc](https://github.com/schollz/croc).
Choose what to send, give the other person the three-word code, and it is on its
way, end-to-end encrypted. It also works with the croc command line (version 11)
and, through the link, with a browser.

## Download

| Platform | Package | Notes |
| --- | --- | --- |
| **macOS** 13+ | [DMG](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-macos-universal.dmg) | Apple silicon and Intel. On first launch, allow it in **System Settings → Privacy & Security → Open Anyway** |
| **Windows** 10+ | [x64 installer](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-windows-x64-setup.exe) · [ARM64](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-windows-arm64-setup.exe) | If SmartScreen appears, **More info → Run anyway** |
| **Linux** x64 | [.deb](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-linux-x64.deb) · [AppImage](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-linux-x64.AppImage) | Ubuntu 24.04, Debian 13 or newer for the .deb. The AppImage needs FUSE |
| **Linux** ARM64 | [.deb](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-linux-arm64.deb) · [AppImage](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-linux-arm64.AppImage) | Arch packages are on the [release page](https://github.com/envermeister/pee2pee/releases/latest) |
| **Android** 11+ | [APK](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-android-arm64.apk) | Signed with the project's own key. Allow installing from your browser |
| **iPhone, iPad** | [Unsigned IPA](https://github.com/envermeister/pee2pee/releases/latest/download/pee2pee-ios-unsigned.ipa) | Sign it with your own Apple ID using AltStore or Sideloadly |

Windows, macOS and the iPhone package are not signed with a paid certificate,
which is why those systems ask before the first launch. Checksums of every file
are in `SHA256SUMS.txt` on the release page.

## Features

- Files, folders, messages and links
- A code, a QR code or a link for the other side
- **Nearby devices:** find phones and computers on the same Wi-Fi and send
  without a code, with LocalSend v2.2 over mutual TLS (plain HTTP for older
  devices), including the official LocalSend apps
- Favorite devices, Quick Save for them, a receive PIN, selective receives and
  SHA-256 verification
- Light and dark themes, and a progress bar that lives up to the name: it slows
  to a drip when the transfer does, and holds still when the system is set to
  reduce motion
- On a phone: pick photos, files or a whole folder. Android saves to
  **Downloads › pee2pee**, iOS to **Files › On My iPhone › pee2pee**
- Optional: hidden mode, local network only, comparing two words before anything
  is sent, your own relay
- No webview: each platform's own views, drawn by [NSGo](https://nsgo.dev)

## Privacy

- Files are end-to-end encrypted with a key made from the code. Give the code
  only to the person who should receive.
- **Nearby (LocalSend):** discovery uses IPv4 multicast, with a local network
  scan as a fallback. Your device name, IP address and certificate fingerprint
  are visible to other devices on that Wi-Fi. Files go directly between the two
  devices, with mutual TLS unless you turn on plain HTTP for an older device.
  You can turn Nearby discovery off in Settings.
- Devices on the same network connect directly. Over the internet, transfers of
  128 MB or more try a direct connection first, and the rest go through a relay,
  which cannot read them. croc's public relays are used unless you set your own.
- **By default, the relay and the other side can see your IP address.** Hidden
  mode sends everything through a SOCKS5 proxy, such as Tor, and always uses a
  relay. If the proxy doesn't answer, nothing is sent. Tor has to be installed
  and running: its service listens on `127.0.0.1:9050`, Tor Browser on
  `127.0.0.1:9150`, Orbot on Android on `127.0.0.1:9050`.
- The link and the QR code point to getcroc.com, croc's web client. Opening the
  link in a browser tells that site the code. Use the code itself to avoid it.
- croc sends a permanent ID of the machine to the other side. pee2pee leaves it
  out.
- There are no analytics. The history stays on your device, holds no codes or
  messages, and can be turned off.

## Known limits

- croc's **Local network only** mode is a desktop setting. The **Nearby**
  LocalSend transport also works on phones.
- The phone versions have been exercised in a simulator and an emulator, not on
  a physical phone yet. On an iPhone, keep the app on screen for long transfers:
  iOS grants only a little background time.
- One transfer at a time, as croc keeps its proxy in a process-wide setting.
- In soak testing, a few transfers through croc's public relays stalled near the end. **Try again** starts a fresh transfer and succeeds; see [issue #1](https://github.com/envermeister/pee2pee/issues/1).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/nearby-dark.png">
  <img src="docs/nearby-light.png" width="480" alt="Nearby: a discovered iPhone with favorite and Send buttons">
</picture>

## Build

You need Go 1.27.5 or later and `nsgo`:

```sh
brew install nsgo-dev/tap/nsgo

nsgo dev                        # run it, reloading on save
nsgo test . ./internal/...      # test it
nsgo build -target macos_arm64  # package it into dist/
```

Other targets: `macos_universal`, `windows_x64`, `windows_arm64`, `linux_x64`,
`linux_arm64`, `android_arm64` and `ios`. Phone builds need the Android SDK or
Xcode. See [CONTRIBUTING.md](CONTRIBUTING.md) for the layout, tests, the
walkthrough GIF and releasing.

## License

[MIT](LICENSE). croc is by Zack Scholl and its contributors, under the MIT
license. The LocalSend implementation in `internal/localsend` is adapted from
[Hando](https://github.com/nsgo-dev/nsgo-hando) by ONEO, also MIT. NSGo is under
the Apache License 2.0. Hando's anonymous usage statistics are not included.
