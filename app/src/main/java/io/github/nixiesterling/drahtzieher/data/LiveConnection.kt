package io.github.nixiesterling.drahtzieher.data

import io.github.nixiesterling.drahtzieher.core.mobile.Connection
import io.github.nixiesterling.drahtzieher.core.mobile.Engine
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile

/** A connection as the live view shows it, independent of the core. */
data class LiveConnection(
    val id: Long,
    val protocol: String,
    val uid: Int,
    val app: AppInfo,
    val domain: String,
    val ip: String,
    val port: Int,
    val route: String,
    val tunnel: String,
    val state: Long,
    val error: String,
    val list: String,
    val started: Long,
    val ended: Long,
    val sent: Long,
    val received: Long,
) {
    val isDns get() = protocol == "DNS"
    val isBlocked get() = route == Mobile.RouteBlocked

    /** Whether [text] occurs in the app, the domain or the address. */
    fun matches(text: String): Boolean {
        val wanted = text.trim()
        return wanted.isEmpty() ||
            app.name.orEmpty().contains(wanted, ignoreCase = true) ||
            domain.contains(wanted, ignoreCase = true) ||
            address(ip, port).contains(wanted, ignoreCase = true)
    }
}

/** IPv6 addresses need brackets, or the port would look like a part of them. */
fun address(ip: String, port: Int) = if (':' in ip) "[$ip]:$port" else "$ip:$port"

/** Reads the recent connections, newest first. Slow, so not for the main thread. */
fun Engine.liveConnections(apps: AppDirectory): List<LiveConnection> {
    val list = connections(MAX_CONNECTIONS)
    return List(list.size().toInt()) { list.get(it.toLong()).toLive(apps) }
}

private fun Connection.toLive(apps: AppDirectory) = LiveConnection(
    id = id,
    protocol = protocol,
    uid = uid,
    app = apps.find(uid),
    domain = domain,
    ip = ip,
    port = port,
    route = route,
    tunnel = tunnel,
    state = state,
    error = error,
    list = list,
    started = started,
    ended = ended,
    sent = sent,
    received = received,
)

private const val MAX_CONNECTIONS = 1000L
