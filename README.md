# Drahtzieher

An Android app (Android 10 and later, no root) that combines WireGuard VPN with
traffic inspection and rule-based routing.

The name is German for "wire puller": someone who pulls the strings behind the scenes.

**Status:** The app sends the traffic of the phone through WireGuard tunnels, directly or
nowhere, with rules by app and network. A live view shows all connections, and packets can be
recorded for Wireshark.

## Planned

- Different behavior at home and on the road
- Rules by domain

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
