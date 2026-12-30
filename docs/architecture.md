# Architecture

Drahtzieher has two parts:

| Part | Language | Responsibility |
|---|---|---|
| `app/` | Kotlin | User interface, Android VPN service, Wi-Fi and mobile network detection |
| `core/` | Go | Packets, rules, WireGuard, inspection |

`core/mobile` connects the two. The `gomobile` tool turns it into
`app/libs/core.aar`, which Kotlin uses like any other library.

Inside the core:

| Package | Responsibility |
|---|---|
| `engine` | Accepts packets, turns them into connections and forwards them |
| `outbound` | Ways out of the phone, only "direct" so far |
| `mobile` | Interface to Kotlin |

**Available today:** all TCP and UDP connections go directly to the network. There are
no rules and no encryption yet.

## From packets to connections

Android gives a VPN app raw IP packets. The engine feeds them to gVisor, a network
stack that runs inside the app and plays the remote side of every connection. For each
one, the engine opens a real connection to the destination and copies the data across.

- **DNS:** The phone sees the virtual server `198.18.53.2`. The engine passes queries on
  to the DNS servers of the current network, so switching networks just works.
- **No loops:** The app excludes itself from the VPN. Otherwise its own connections
  would end up in the engine again.
- **Ping does not work:** ICMP is dropped. gVisor would answer pings itself and make
  every host look reachable.
- **Local network:** The app targets Android 16, because newer targets need an extra
  permission for connections to the local network.

## Planned path of a connection

1. Android hands the traffic of all apps to our VPN service.
2. The core identifies the connection: app, destination IP, port and, if possible, domain.
3. It checks the rules from top to bottom. The first match wins.
4. The connection goes straight to the network, through a tunnel, or is blocked.
5. The result shows up in the live view and, on request, in the PCAP export.

## Why a custom core?

WireGuard on its own only routes by destination IP. For rules by app, domain or
Wi-Fi, the core has to accept each connection individually and forward it itself.
