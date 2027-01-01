# User guide

Drahtzieher sends the traffic of your phone through WireGuard tunnels, directly to the
network, or nowhere. You decide by app, IP network and Wi-Fi. This guide describes version 0.17.0.

- [First start](#first-start)
- [Tunnels](#tunnels)
- [Routing](#routing)
- [Profiles](#profiles)
- [Live](#live)
- [DNS](#dns)
- [Filter](#filter)
- [Capture](#capture)
- [Examples](#examples)
- [Troubleshooting](#troubleshooting)
- [Limits](#limits)

The app has five tabs:

| Tab | Purpose |
|---|---|
| VPN | Start and stop, choose the profile and tunnel, block IPv4 or IPv6 |
| Routing | Rules for networks and apps |
| Live | See which app connects where |
| DNS | Choose and check DNS servers, block ads and trackers |
| Capture | Record packets for Wireshark |

## First start

1. Open **VPN** and tap **Start**.
2. Allow the notification and accept Android's VPN request.
3. The status now says "On – all traffic goes direct, without encryption". The app is
   running, but without a tunnel.
4. Open a website and check that the connection appears in **Live**.

On GrapheneOS, Drahtzieher needs the network permission. If it is missing, the app shows a
red message and the button **Open app settings**.

### Keeping it on

In the VPN section of the Android settings, the gear next to Drahtzieher has two switches:

- **Always-on VPN:** Android starts Drahtzieher after every reboot.
- **Block connections without VPN:** No app gets through while Drahtzieher is off. Only turn
  this on once everything works.

Android allows one active VPN. Starting another VPN app stops Drahtzieher.

## Tunnels

A tunnel is a WireGuard configuration from your server.

### Adding and selecting

1. In **VPN**, tap **Import file** (a `.conf` file) or **Scan QR code**.
2. Give the tunnel a name and tap **Save**.
3. Tap the tunnel in the list. It now gets everything without a rule of its own.
4. While the VPN is running, the status says "On – connected through …".

**Direct** in the list means: no tunnel for anything without a rule.

### The configuration

```ini
[Interface]
PrivateKey = (secret key of the phone)
Address = 10.0.0.2/32
DNS = 10.0.0.1

[Peer]
PublicKey = (public key of the server)
Endpoint = vpn.example.com:51820
AllowedIPs = 0.0.0.0/0, ::/0
```

| Line | Meaning |
|---|---|
| `AllowedIPs = 0.0.0.0/0, ::/0` | The tunnel accepts everything |
| `AllowedIPs = 192.168.1.0/24` | The tunnel only accepts this network, the rest goes direct |
| `Table = off` (below `[Interface]`) | The tunnel only gets what you assign to it in **Routing** |
| `DNS = 10.0.0.1` | This DNS server is used while the tunnel is selected |
| `DNS = 10.0.0.1, home.lan` | Names below `home.lan` are always looked up through this tunnel |

A tunnel never accepts anything outside `AllowedIPs`, not even because of a rule.

### Editing, copying, deleting

Tap **Edit** next to a tunnel to change its name and configuration.

- **Keep the old version as a copy** stores the old version as a second tunnel.
- **Show secret keys** reveals the keys. The editor blocks screenshots.
- If you rename a tunnel, your rules follow.
- If you delete a tunnel that rules use, their traffic is blocked until you change them.

### Several tunnels at once

You select one tunnel for everything else. Others start on their own as soon as an enabled
route or an app rule uses them. The **VPN** tab shows their status.

### Tunnel through tunnel

With **Connect through** in the editor, a tunnel reaches its server through another tunnel.

- The choice only appears if there are at least two tunnels.
- `AllowedIPs` of the outer tunnel must contain the address of the inner server.
- If the outer tunnel fails, the inner one is blocked, too.
- It is slower and uses more battery.

## Routing

Drahtzieher checks every new connection from top to bottom. The first match wins:

1. **Block IPv4** and **Block IPv6** in the **VPN** tab
2. **Routes:** the most specific one, `10.1.2.0/24` before `10.0.0.0/8`
3. **Rules for apps**
4. **Everything else:** the choice for **All other apps**, by default the selected tunnel or
   direct

So a route even applies to apps you have blocked. Changes take effect immediately: open
connections that would now take another way are ended.

### Networks

1. Open **Routing → Networks** and tap **Add route**.
2. Enter one or more IP addresses or networks.
3. Below **Send to**, choose a tunnel, **Direct** or **Block**.
4. Add a name if you like, and tap **Save**.

**Fill in** offers presets:

| Preset | Adds |
|---|---|
| Private networks | The usual home and company networks |
| Current Wi-Fi | The network of the Wi-Fi you are in |
| From … | `AllowedIPs` of a tunnel |
| Load file | A list from a text file of up to 1 MB |

The switch pauses a route without deleting it. `0.0.0.0/0` is not allowed as a route; select a
tunnel in the **VPN** tab instead.

If **Add to AllowedIPs** appears, the tunnel does not accept that network yet. The button only
changes the phone. The server must still be able to reach the network and forward to it.

### Apps

Open **Routing → Apps**, tap an app and choose its way:

| Choice | Effect |
|---|---|
| Default | Like **All other apps** |
| Selected tunnel | Through the tunnel selected in the **VPN** tab, blocked if there is none |
| The name of a tunnel | Only through this tunnel |
| Direct | Always past the tunnel |
| Block | No connections, unless a route allows them |

**All other apps** at the top applies to apps without a rule. **With rules** only shows apps
that have one, and **Show system** includes system apps.

### Checking where something goes

In **Networks**, type an address into "Where does this IP address go?". The app names the way and the route behind it. The check does not consider rules for single apps.

## Profiles

A profile remembers the selected tunnel, routes, app rules, blocked protocols, DNS servers
and the DNS filter. The tunnels themselves are shared by all profiles.

### Adding a profile

1. In **VPN**, tap **Manage…**, then **New profile from the current one**.
2. Enter a name. The new profile starts as a copy of the current one.
3. Close the window and tap the new profile.
4. Choose its tunnel, rules and DNS servers. Changes only affect the profile in use.

### Switching with the Wi-Fi

1. Open **Manage…**. When asked, allow precise location, and then **Allow all the time**.
2. Tap **Remember "…"** to assign the current Wi-Fi to a profile. Use **Add Wi-Fi by name** for
   others.
3. Close the window and choose **Automatic** as the profile.

Everywhere else, and with mobile data, the app uses the profile called "Default" unless you
renamed it. It shows the profile in use and the reason. Tapping a profile ends automatic
switching.

Android only reveals the name of a Wi-Fi with the location permission and with location
switched on. The app does not use GPS. Without a name, the default profile is used.

Open Wi-Fis never switch the profile, even if they are in the list, because anyone can set up
another one with the same name. The Wi-Fi needs a password (WPA2 or WPA3) or a company login.
On Android 10 and 11, the app cannot check that, so it always uses the default profile there.

> [!WARNING]
> Those who know the password of your Wi-Fi can set up a copy of it. Make the default profile the strictest one, and send sensitive traffic through the tunnel at home, too.

## Live

Live shows the last 1000 connections with their app, destination, amount of data and state.
The list only exists in memory and is gone once the VPN stops.

- Search by app, domain or address. **Open only** hides finished connections, **Show DNS**
  includes name lookups, and **Blocked** only shows what rules or the filter have blocked.
- Tap a connection for its address, port, way and, if it failed, the reason.
- **Route…** creates a route for its address, and **App rule…** a rule for its app.

Drahtzieher cannot see the content of encrypted connections, only where they go.

## DNS

DNS servers translate names into addresses. If they do not answer, nearly nothing works.

| Choice | Servers |
|---|---|
| Automatic | From the selected tunnel, or else from the current network |
| Quad9, Cloudflare | Public providers |
| Custom | Your own, such as a router or Pi-hole. Confirm with **Apply** |

**Status** shows the servers in use, answered and failed queries, and the last error. Queries
are not encrypted unless they go through a tunnel.

## Filter

The filter blocks ads, trackers and dangerous websites by their names. Apps that look up a name
on a list are told that it does not exist.

1. In **DNS**, turn on **Filter** and tap **Lists…**.
2. Choose one list for ads and trackers. **Pro** is recommended by its author.
3. If you like, add a list against dangerous websites.
4. Close the window. In a Wi-Fi, the lists are downloaded right away. Otherwise tap **Update now**.

The built-in choices are the [lists by HaGeZi](https://github.com/hagezi/dns-blocklists). With
**Add list**, you can use any other list with an `https://` address. The file may contain plain
domains, a hosts file or lines such as `||example.com^`.

### If something stops working

1. In **Live**, tap **Blocked** and look for the domain.
2. Tap it. **Blocked by** names the list. **Allow domain** makes an exception.

Your exceptions and your own blocked domains are at the bottom of **Lists…**. Exceptions win
against all lists. Apps and websites may remember old answers, so restart them if nothing changes.

### Updates

Choose between daily without mobile data, daily with any network, and only when you tap
**Update now**. This applies to all profiles. Automatic updates only happen while the VPN is on.

Downloads take the same way as **All other apps**, so they go through the selected tunnel. While
the VPN is off, **Update now** asks first, because the download then goes past any tunnel.

### What it cannot do

- Apps that use their own encrypted DNS or fixed addresses get around the filter. The list
  **DoH/VPN/Tor/Proxy Bypass** helps against some of them, but can also block VPN and Tor apps.
- If **Private DNS** in the Android settings names a provider, the filter sees nothing. Choose
  **Off** or **Automatic** there.
- Ads from the same domain as the content stay, such as those on YouTube.
- There are no exceptions for single apps.
- If a list is missing or damaged, its domains are not blocked. The **DNS** tab shows that.

## Capture

1. Start the VPN and choose **IPv4 + IPv6**, **IPv4 only** or **IPv6 only**.
2. Turn on **Record packets**, use the app you want to examine, and turn it off again.
3. **Save** stores the file, **Share** sends it to another app. Open it with Wireshark.

A recording ends at 100 MB or when the VPN stops. It shows the real destinations, because
packets are recorded before they enter a tunnel.

> [!WARNING]
> Unencrypted content is readable in the file. Be careful who you share it with.

## Examples

### Reach your home network on the road, everything else direct

1. In **VPN**, select **Direct**.
2. In **Networks**, add a route for your home network, such as `192.168.1.0/24`, to your home
   tunnel.
3. If the route shows **Add to AllowedIPs**, tap it.

### Everything through the tunnel, but reach printers and NAS in the Wi-Fi

1. In **VPN**, select the tunnel.
2. While in that Wi-Fi, add a route with the preset **Current Wi-Fi** to **Direct**.

### One app through a second server

1. Import the second tunnel without selecting it.
2. In **Routing → Apps**, tap the app and choose the name of that tunnel.

### Direct at home, protected elsewhere

1. In **Manage…**, rename the profile "Default" to "Away", and select the tunnel in it.
2. Add a profile "Home" and select **Direct** in it.
3. Assign your Wi-Fi to "Home". Everywhere else, the app uses "Away".
4. Choose **Automatic**.

## Troubleshooting

| What you see | What to do |
|---|---|
| Nothing works, red message about the network permission | Turn it on in the app settings and restart the VPN |
| "DNS servers are not answering" | Choose other servers in the **DNS** tab, such as Quad9 |
| "no answer from …" | Check that the server is running, its address, port and keys, and that the UDP port is open in the router |
| "answers, but no data comes back" | Check DNS and `AllowedIPs`. The server must forward packets (IP forwarding, NAT) |
| "the server name of … cannot be found" | Check the spelling of the server name, and DNS |
| An app or website does not work since the filter is on | Tap **Blocked** in **Live** and allow the domain |
| An app does not work | Find it in **Live**, tap red entries and read the reason |
| Wrong profile with **Automatic** | Switch on location, check for "Allow all the time", and compare the exact Wi-Fi name |
| Printer or NAS out of reach | Add a route for **Current Wi-Fi** to **Direct** |

To narrow it down, select **Direct** for a moment. If that works, the problem is the tunnel or
its server. Otherwise it is more likely DNS or a rule.

## Limits

- **No silent detour:** If a tunnel is missing or does not answer, its traffic is blocked and
  never goes direct instead.
- **No rules by domain:** Large services change their addresses often, so use an app rule for them.
- **DNS queries** do not follow rules for apps. Even blocked apps can look up names.
- **Ping** does not work while Drahtzieher is running. That is not a sign of a problem.
- **IPv6:** If the selected tunnel takes all IPv4 traffic but does not mention IPv6, IPv6 is
  blocked.
- **Changing networks:** A few packets may still follow the old profile.
