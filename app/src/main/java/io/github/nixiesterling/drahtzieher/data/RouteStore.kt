package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import androidx.core.content.edit

/** Sends [networks], separated by commas, to [target], which is an action of the core. */
data class Route(
    val id: Long,
    val name: String,
    val networks: String,
    val target: String,
    val enabled: Boolean = true,
) {
    val count get() = networks.count { it == ',' } + 1

    /** What to call the route in lists. */
    val title get() = name.ifEmpty { networks.take(60) }
}

/** The routing table of a [profile][ProfileStore]. For the same network, the first route counts. */
class RouteStore(context: Context, profile: Long = ProfileStore(context).active) {
    private val preferences = context.profilePreferences("routes", profile)

    var routes: List<Route>
        get() = decodeRoutes(preferences.getString(ROUTES, null).orEmpty())
        private set(value) = preferences.edit { putString(ROUTES, encodeRoutes(value)) }

    /**
     * Replaces the route with the same ID, or adds it with a new one if the ID is 0.
     * New routes go to the top, so they win against older ones for the same network.
     */
    fun save(route: Route) {
        val old = routes
        routes = if (route.id == 0L) {
            listOf(route.copy(id = (old.maxOfOrNull { it.id } ?: 0) + 1)) + old
        } else {
            old.map { if (it.id == route.id) route else it }
        }
    }

    fun delete(id: Long) {
        routes = routes.filter { it.id != id }
    }

    fun replaceTarget(old: String, new: String) {
        routes = routes.map { if (it.target == old) it.copy(target = new) else it }
    }

    private companion object {
        const val ROUTES = "routes"
    }
}

// One route per line, with fields separated by tabs.
internal fun encodeRoutes(routes: List<Route>): String = routes.joinToString("\n") {
    val name = it.name.replace(Regex("\\p{C}+"), " ").trim()
    listOf(it.id, if (it.enabled) 1 else 0, it.target, it.networks, name).joinToString("\t")
}

internal fun decodeRoutes(text: String): List<Route> = text.lines().mapNotNull { line ->
    val fields = line.split('\t')
    val id = fields[0].toLongOrNull()
    if (id == null || fields.size != 5) return@mapNotNull null
    // Version 0.13 also stored domains, which the core does not accept.
    val networks = fields[3].split(',').filterNot { ':' !in it && it.any(Char::isLetter) }.joinToString(",")
    if (networks.isEmpty()) return@mapNotNull null
    Route(id = id, enabled = fields[1] == "1", target = fields[2], networks = networks, name = fields[4])
}
