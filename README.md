# Drahtzieher

An Android app (Android 10 and later, no root) that combines WireGuard VPN with
traffic inspection and rule-based routing.

The name is German for "wire puller": someone who pulls the strings behind the scenes.

**Status:** The app sends the traffic of the phone through WireGuard tunnels, directly or
nowhere, with rules by app and network. A DNS filter blocks ads and trackers. Profiles can change with the Wi-Fi. A live view shows all connections, and packets can be
recorded for Wireshark.

See the [user guide](docs/guide.md) for how to use it.

## Installing

Drahtzieher has its own [F-Droid repository](https://github.com/NixieSterling/fdroid), which
also provides updates. In F-Droid, open **Settings → Repositories** and add this address:

```
https://nixiesterling.github.io/fdroid/repo?fingerprint=962880A9DEA324CC7F4AE7D4A883296990D66A3BA43BA1D0ED73BE50BDD9688D
```

## Technology

- **Kotlin** for the user interface and Android integration
- **Go** for the network core

See [docs/roadmap.md](docs/roadmap.md) for the order of work and
[docs/architecture.md](docs/architecture.md) for how the parts fit together.

## Building

Requires Go, JDK 21 and the Android SDK with NDK 28.2.13676358.

```sh
export JAVA_HOME=/usr/lib/jvm/java-21-openjdk
export ANDROID_HOME=~/Android/Sdk
scripts/build-core.sh
./gradlew assembleDebug
```

The APK ends up in `app/build/outputs/apk/debug/`. Every run under *Actions* on GitHub
also has an APK attached.

## Contributing

Bug reports and ideas are welcome as issues. Please report security problems
privately, as described in the [security policy](SECURITY.md). Pull requests are
limited to the maintainer.

## License

Copyright 2026 NixieSterling. Drahtzieher is free software under the
[Apache License 2.0](LICENSE). The libraries in the app are listed with their licenses in
[licenses.txt](app/src/main/assets/licenses.txt), which the app also shows. Update that file
when a library is added or removed.

WireGuard is a registered trademark of Jason A. Donenfeld. This project is not affiliated
with or endorsed by the WireGuard project.
