# Drahtzieher

An Android app (Android 10 and later, no root) that combines WireGuard VPN with
traffic inspection and rule-based routing.

The name is German for "wire puller": someone who pulls the strings behind the scenes.

**Status:** The app sends the traffic of the phone through one WireGuard tunnel, or
directly without encryption. It can record packets for Wireshark. There are no rules yet.

## Planned

- Several WireGuard tunnels at the same time
- Rules by network (Wi-Fi, mobile data), destination IP/port, app and domain
- One action per connection: direct, tunnel or block
- Live view of connections with DNS and SNI, PCAP export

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
