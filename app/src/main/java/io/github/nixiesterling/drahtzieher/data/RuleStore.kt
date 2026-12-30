package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import androidx.core.content.edit
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.core.mobile.Rules

/** Which way connections take, as chosen by the user in a [profile][ProfileStore], together with [RouteStore]. */
class RuleStore(context: Context, profile: Long = ProfileStore(context).active) {
    private val routes = RouteStore(context, profile)
    private val packages = context.packageManager
    private val preferences = context.profilePreferences("rules", profile)

    var blockIPv4: Boolean
        get() = preferences.getBoolean(BLOCK_IPV4, false)
        set(value) = preferences.edit { putBoolean(BLOCK_IPV4, value) }

    var blockIPv6: Boolean
        get() = preferences.getBoolean(BLOCK_IPV6, false)
        set(value) = preferences.edit { putBoolean(BLOCK_IPV6, value) }

    /** What happens to apps without their own rule. */
    var others: String
        get() = preferences.getString(OTHERS, null) ?: Mobile.ActionDefault
        set(action) = preferences.edit { putString(OTHERS, action) }

    /** Sets the action for one app, which can consist of several [packageNames]. */
    fun setApp(packageNames: List<String>, action: String) = preferences.edit {
        for (name in packageNames) {
            if (action == Mobile.ActionDefault) remove(APP + name) else putString(APP + name, action)
        }
    }

    /** The actions by UID. Rules of apps that are not installed are left out. */
    fun apps(): Map<Int, String> = preferences.all.entries
        .filter { it.key.startsWith(APP) }
        .mapNotNull { (key, action) ->
            // Stored by name, because an app gets a new UID when it is installed again.
            val uid = runCatching { packages.getPackageUid(key.removePrefix(APP), 0) }.getOrNull()
            if (uid == null || action !is String) null else uid to action
        }
        .toMap()

    /** The tunnels that enabled routes and app rules send traffic to. */
    fun tunnels(): Set<String> =
        (routes.routes.filter { it.enabled }.map { it.target } + apps().values).mapNotNull(::tunnelOf).toSet()

    /** Keeps routes and app rules working when a tunnel gets another name. */
    fun renameTunnel(old: String, new: String) {
        val target = tunnelTarget(new)
        preferences.edit {
            for ((key, action) in preferences.all) if (action == tunnelTarget(old)) putString(key, target)
        }
        routes.replaceTarget(tunnelTarget(old), target)
    }

    fun toCore(): Rules = Mobile.newRules().also { rules ->
        rules.blockIPv4 = blockIPv4
        rules.blockIPv6 = blockIPv6
        rules.setOthers(others)
        for ((uid, action) in apps()) rules.setApp(uid, action)
        for (route in routes.routes) if (route.enabled) rules.addRoute(route.networks, route.target)
    }

    private companion object {
        const val BLOCK_IPV4 = "blockIPv4"
        const val BLOCK_IPV6 = "blockIPv6"
        const val OTHERS = "others"
        const val APP = "app:"
    }
}
