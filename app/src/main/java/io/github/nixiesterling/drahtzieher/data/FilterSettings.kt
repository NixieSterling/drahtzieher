package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import java.net.IDN

/** Which names apps can look up, as chosen by the user in a [profile][ProfileStore]. */
class FilterSettings(context: Context, profile: Long = ProfileStore(context).active) {
    // The same file as in DnsSettings.
    private val preferences = context.profilePreferences("dns", profile)

    var enabled: Boolean
        get() = preferences.getBoolean(ENABLED, false)
        set(value) = preferences.edit { putBoolean(ENABLED, value) }

    /** The IDs of the lists in use. Some may no longer exist in the [BlocklistStore]. */
    var lists: Set<String>
        get() = preferences.lines(LISTS).toSet()
        set(value) = preferences.edit { putLines(LISTS, value) }

    /** Exceptions that win against all lists. */
    val allowed: List<String> get() = preferences.lines(ALLOWED)

    /** Domains that are blocked even if they are on no list. */
    val blocked: List<String> get() = preferences.lines(BLOCKED)

    /** Always lets apps look up [domain], which must be normal. */
    fun allow(domain: String) = change(allowed + domain, blocked - domain)

    /** Never lets apps look up [domain], which must be normal. */
    fun block(domain: String) = change(allowed - domain, blocked + domain)

    /** Leaves the decision about [domain] to the lists. */
    fun forget(domain: String) = change(allowed - domain, blocked - domain)

    private fun change(allowed: List<String>, blocked: List<String>) = preferences.edit {
        putLines(ALLOWED, allowed.distinct().sorted())
        putLines(BLOCKED, blocked.distinct().sorted())
    }

    private companion object {
        const val ENABLED = "filter"
        const val LISTS = "filterLists"
        const val ALLOWED = "filterAllowed"
        const val BLOCKED = "filterBlocked"
    }
}

/** Checks a domain typed by the user. Throws an exception with the reason if it is none. */
fun normalizeDomain(input: String): String =
    Mobile.normalizeDomain(runCatching { IDN.toASCII(input.trim()) }.getOrDefault(input))

// Profiles can only copy texts and switches, so lists are stored as text.
internal fun SharedPreferences.lines(key: String): List<String> =
    getString(key, null).orEmpty().lines().filter { it.isNotEmpty() }

internal fun SharedPreferences.Editor.putLines(key: String, lines: Collection<String>) {
    putString(key, lines.joinToString("\n"))
}
