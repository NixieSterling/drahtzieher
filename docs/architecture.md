# Architecture

Drahtzieher has two parts:

| Part | Language | Responsibility |
|---|---|---|
| `app/` | Kotlin | User interface, Android VPN service, Wi-Fi and mobile network detection |
| `core/` | Go | Packets, rules, WireGuard, inspection |

`core/mobile` connects the two. The `gomobile` tool turns it into
`app/libs/core.aar`, which Kotlin uses like any other library.

**Available today:** only the skeleton. The app asks the core for its version.

## Planned path of a connection

1. Android hands the traffic of all apps to our VPN service.
2. The core identifies the connection: app, destination IP, port and, if possible, domain.
3. It checks the rules from top to bottom. The first match wins.
4. The connection goes straight to the network, through a tunnel, or is blocked.
5. The result shows up in the live view and, on request, in the PCAP export.

## Why a custom core?

WireGuard on its own only routes by destination IP. For rules by app, domain or
Wi-Fi, the core has to accept each connection individually and forward it itself.
