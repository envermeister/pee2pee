# Contributing

Issues and pull requests are welcome. Before opening a pull request, run:

```sh
gofmt -l .
nsgo check ./...
nsgo check -target ios,android ./...
nsgo test . ./internal/...
nsgo test -target macos .
```

## How the code works

`internal/transfer` runs croc in the app's own process and knows nothing of the
interface. `transfer.Send` and `transfer.Receive` take a context, a config and a
handler; the handler hears the code, the stages, progress and the two questions
croc asks (accepting an offer, comparing words). One transfer runs at a time,
because croc keeps its proxy in a process-wide setting and prints received text
to standard output.

The files beside `main.go` are the interface, in [NSGo](https://nsgo.dev):

| File | What it holds |
| --- | --- |
| `app.go` | State, starting and stopping a transfer, the questions |
| `view.go` | The window, pages, the QR code |
| `send.go`, `receive.go`, `transfer.go` | The screens of a transfer |
| `settings.go`, `history.go` | The other pages |
| `phone.go` | What differs on a phone: copies of picked files, the receive folder, back, keeping a transfer alive |
| `nearby.go`, `nearby_send.go`, `nearby_receive.go`, `nearby_view.go` | LocalSend discovery, sending, receiving, favorites, Quick Save and the Nearby page |
| `internal/localsend` | LocalSend v2.2, adapted from Hando (MIT), with its license and `nsgo-vendor.yaml` |
| `theme.go` | The yellow theme and the embedded logo |
| `flow.go` | The animated drawings |
| `third_party/machineid` | Replaces croc's machine ID library, so no permanent ID is sent |

Tests use `nsgotest` with a fake backend in `app_test.go`; the engine has its own
tests in `internal/transfer`. `screenshot_test.go` takes the README's stills, and
`walkthrough_test.go` the frames of the GIF, on a Mac:

```sh
nsgo test -target macos -run TestScreens .
tool/walkthrough.sh   # needs ffmpeg; writes docs/walkthrough.gif
```

On a phone, `TestPhone` checks the phone paths (`nsgo test -target android -run
TestPhone .`), and `TestRealTransfer` moves real bytes against the croc command
line. `TestNearby*` exercises LocalSend over HTTP and mutual TLS, PINs,
selective receives, Quick Save, folders and messages; on Android it also checks
real multicast discovery where the machine supports it. `tool/phonecheck.sh` drives the other side: it needs a croc 11 binary in
`CROC`, starts a relay on `127.0.0.1:9009`, and takes `TARGET` and `DEVICE`.

## Signing keys

`android/pee2pee-release.p12` and `android/key.properties` are **not** in the
repository and must never be published. Without them `nsgo build` still writes an
unsigned APK. The release workflow reads the same key from the
`ANDROID_KEYSTORE_BASE64` and `ANDROID_KEYSTORE_PASSWORD` secrets. Keep a backup
of the key: if it changes, users cannot update over an older install.

## Releasing

1. Raise `version` in `nsgo.yaml` and write `docs/releases/vX.Y.Z.md`.
2. Run the tests above, then `git tag vX.Y.Z && git push origin main vX.Y.Z`.

The **Release** workflow builds every package, starts the macOS, Windows and
Linux apps as a smoke test, and publishes them with those notes. Started by hand
it only builds and tests. macOS packages are ad hoc signed; to notarize them, add
a Developer ID identity and notarization credentials and pass them to
`nsgo build`.
