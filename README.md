# Hatch

Hatch is the on-phone control surface for a Termux dev setup, bundled with
**kit**, the toolkit it drives.

- **`app/`** — **Hatch** (`dev.kit.console`), the Android app. A Jetpack
  Compose console that shows kit's status and launches your tools.
- **`toolkit/`** — **kit**, the Go CLI/daemon. Manages the phone dev setup as
  modules with layered config, a local daemon, and an MCP server for agents.
  The daemon enforces each agent's tier. Hatch talks to this daemon.

Built and used on Samsung Galaxy foldables (Android 16 / One UI 8). Other
arm64 Android phones should work but are unverified.

## Install (prebuilt release)

Grab the latest [release](https://github.com/mikehenken/hatch/releases/latest).
It ships three assets:

| Asset | What it is | Where it runs |
|-------|-----------|---------------|
| `hatch-<version>.apk` | the Hatch Android app (debug-signed, sideloadable) | Android |
| `kit-android-arm64` | the kit CLI/daemon | Termux (arm64) |
| `kit-linux-arm64` | the kit CLI (static) | proot/Ubuntu guest, CI |

### On the phone, from Termux

```bash
# one-liner installer (downloads the latest release, installs kit, opens the APK)
curl -fsSL https://raw.githubusercontent.com/mikehenken/hatch/main/scripts/install-s22.sh | bash
```

Or do it by hand:

```bash
v=$(curl -fsSL https://api.github.com/repos/mikehenken/hatch/releases/latest | grep -oE '"tag_name": "[^"]+"' | cut -d'"' -f4)
base="https://github.com/mikehenken/hatch/releases/download/$v"

# 1. kit CLI
curl -fsSL "$base/kit-android-arm64" -o "$PREFIX/bin/kit"; chmod +x "$PREFIX/bin/kit"

# 2. kit core (modules, defaults, schema) + a copy the kitd module links to
mkdir -p ~/.local/share/kit/core
curl -fsSL "$base/kit-core.tar.gz" | tar -xz -C ~/.local/share/kit/core
cp "$PREFIX/bin/kit" ~/.local/share/kit/core/kit

# 3. daemon service on 127.0.0.1:8765
kit install kitd && kit start kitd && kit status

# 4. Hatch app (opens the Android installer — tap Install)
curl -fsSL "$base/hatch-${v#v}.apk" -o ~/hatch.apk
termux-open ~/hatch.apk

# 5. pair the app with the daemon (hands it a token, opens it)
kit pair
```

> The APK is **debug-signed**, so Android will ask you to allow installing
> from this source. That's expected for a sideloaded build.

**The daemon** (`kitd`) runs `kit serve` under runit (termux-services) and is
what the Home screen's banner checks. If it says *"not reachable"*: `kit start kitd`
(or `kit status` / logs at `$PREFIX/var/log/sv/kitd/current`). For the Hatch app
to revive it automatically, Termux needs `allow-external-apps = true` in
`~/.termux/termux.properties` (the installer sets this; restart Termux once).

## Build from source

### Toolkit (`toolkit/`)

Requires Go 1.24+.

```bash
cd toolkit
go test ./... && go vet ./...

# native build for Termux (android/arm64)
go build -o kit .

# static build for the proot guest / CI (linux/arm64)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o kit-linux .

./kit lint      # check every module
```

### App (`app/`)

Requires the Android SDK and JDK 21. On-device (Termux) you also need the
native `aapt2` (the Maven one is x86-64 only).

```bash
cd app
# point Gradle at your SDK (not committed):
echo "sdk.dir=$HOME/android-sdk" > local.properties
./gradlew assembleDebug
# -> app/build/outputs/apk/debug/app-debug.apk
```

`gradle.properties` pins `android.aapt2FromMavenOverride` to the Termux
`aapt2` so the build works on an aarch64 phone. Change or drop that line when
building on a normal x86-64 machine.

## Cutting a release

```bash
# build all artifacts, then:
gh release create v0.7.3 \
  hatch-0.7.3.apk kit-android-arm64 kit-linux-arm64 kit-core.tar.gz SHA256SUMS \
  --title "Hatch 0.7.3" --notes "..."
```

## License

MIT — see [LICENSE](LICENSE).
