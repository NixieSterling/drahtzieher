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
| `outbound` | Direct connections to the network |
| `wireguard` | Reads configurations and sends connections through a tunnel |
| `routing` | Reads networks and domains and finds the most specific route |
| `capture` | Records packets in pcap files |
| `mobile` | Interface to Kotlin |

**Available today:** the user picks one tunnel or "Direct" for everything, and can choose
another way for networks and apps. Several tunnels can run at the same time.

## From packets to connections

Android gives a VPN app raw IP packets. The engine feeds them to gVisor, a network
stack that runs inside the app and plays the remote side of every connection. For each
one, the engine opens a real connection to the destination and copies the data across.

- **DNS:** The phone sees the virtual server `198.18.53.2`. The engine passes queries on
  to the servers chosen in the DNS tab. By default those are the servers of the tunnel, or
  else those of the current network, so switching networks just works.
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

## The WireGuard tunnel

WireGuard encrypts packets, but the engine works with connections. So the tunnel has a
second gVisor network stack that turns connections back into packets.

- **AllowedIPs decide:** For the selected tunnel, matching destinations go through it and the
  rest goes direct, as with WireGuard on other systems. With `Table = off`, only routes and
  app rules use the tunnel. Either way, a tunnel never accepts anything outside AllowedIPs.
- **No silent leaks:** If the server does not answer, its traffic is blocked. If a tunnel
  takes (nearly) all IPv4 traffic but does not mention IPv6, IPv6 is blocked, and vice versa.
- **DNS:** Queries go to the servers in the configuration, unless the user chose others in
  the DNS tab. Without any, they go to the servers of the current network, outside of the tunnel. The app points that out.
- **DNS for domains:** `DNS = 10.0.0.1, home.lan` means that the server only answers for names
  below `home.lan`, always through this tunnel. If the selected tunnel takes all traffic, it
  gets the other queries, too. Queries over TCP, which are rare, ignore domains.
- **Tunnel through tunnel:** With "Connect through", `core/wireguard/bind.go` hands the
  encrypted packets of a tunnel to another one instead of the network. The outer tunnel also
  looks up the name of the server. Packets become smaller to make room for the second
  encryption. If the outer tunnel is missing or does not work, the inner one is blocked.
- **Changing server addresses:** The core looks the server up again when the network
  changes or the server stops answering.
- **Private keys:** `TunnelStore` encrypts configurations with a key from the Android
  Keystore. Error messages never contain values from a configuration.
- **Editing:** `TunnelEditor` checks a configuration before it replaces the old one. Saving
  the tunnel in use restarts the core with it. The editor blocks screenshots and never lets
  Android store unsaved text, because it contains the private key.
- **Ignored settings:** `PostUp` and other wg-quick options for computers have no effect.

## Rules

`core/mobile/paths.go` decides for every new connection. The first match wins:

1. Blocked protocol (IPv4 or IPv6)
2. The routing table: the most specific domain that contains the name of the server
3. The routing table: the most specific network that contains the address
4. The rule for the app: a tunnel, direct or block
5. The choice for all other apps, by default the selected tunnel or direct

- **Changes apply immediately:** Open connections that would now take another way are ended.
- **Routes win against apps:** A route even lets a blocked app through. That is why a route
  cannot cover all addresses.
- **Tunnels start when needed:** The selected one, all that enabled routes or app rules
  use, and those that carry them.
- **No fallback:** If a rule names a tunnel that is missing, does not answer or does not
  accept the address, the connection is blocked. It never goes direct instead.
- **Unknown apps:** If Android cannot tell who owns a connection, step 5 applies.
- **Domains:** Apps connect to addresses, so the engine remembers which names DNS has given
  them. On the ports 80 and 443, it also waits for the name in the first data. If that leads
  another way, it connects again before any data leaves the phone.
- **Shared addresses:** Many names can have the same address. If they lead different ways, or
  the name is unknown, QUIC on port 443 is refused, and apps fall back to TCP.
- **Limits of domains:** Encrypted server names (ECH) are only known if the app uses the DNS of the
  phone. The first attempt may reach the address over the wrong way, but without any data.
  QUIC only has the names from DNS to go by. If an app uses an old DNS answer the engine has not
  seen, and another name is known for the same address, QUIC can take the way of that name.
- **DNS:** Rules do not cover name lookups, so even blocked apps can look up names. If IPv4
  or IPv6 is blocked, DNS answers contain no such addresses. The app's own connections to
  DNS and WireGuard servers are not affected.

## Profiles

A profile is a set of settings: selected tunnel, routes, app rules, blocked protocols and
DNS servers. `ProfileStore` keeps them apart. Tunnels are shared by all profiles.

- **Automatic:** `PlaceWatcher` follows the current network. Known Wi-Fis, other Wi-Fis and
  mobile data can each have a profile. Changing it replaces the core without a gap.
- **Location permission:** Android only reveals the name of the Wi-Fi with this permission,
  "all the time", because the service also runs without the app on the screen. If the name
  is hidden, the Wi-Fi counts as "other".
- **Limits:** The name of a Wi-Fi proves nothing, because anyone can use the same one. When
  the network changes, a few packets may still follow the old profile.
- **Deleted tunnels:** Profiles that had selected the tunnel are blocked, not direct.

## Live view

The engine keeps a log of the last 1000 connections. It exists only in memory and is gone
when the VPN stops or restarts.

- **App:** Android tells the active VPN app who owns a connection (`ConnectionOwner`).
  Android looks up names on behalf of the apps, so DNS queries may belong to the system.
- **Domain:** Taken from the start of a TLS or HTTP connection if possible. Otherwise it is
  the name whose DNS answer last contained the address. That is a good guess, but several
  names can share an address.
- **Nothing is decrypted:** TLS sends the server name in plain text. Encrypted Client Hello
  hides it, and then the view shows a substitute name.

## Packet capture

The capture sees packets where Android hands them over, before they enter a tunnel. So it
shows the real destinations, and the same packets no matter which way they leave the phone.
Traffic that the apps encrypt themselves, such as HTTPS, stays encrypted.

It is off by default, can be limited to IPv4 or IPv6, and ends with the VPN or at 100 MB.
Recordings stay in the private storage of the app until the user shares or saves them.

## Why a custom core?

WireGuard on its own only routes by destination IP. For rules by app, domain or
Wi-Fi, the core has to accept each connection individually and forward it itself.
