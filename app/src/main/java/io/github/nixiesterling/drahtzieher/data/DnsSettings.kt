package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import androidx.core.content.edit

/** The DNS servers chosen by the user in a [profile][ProfileStore]. */
class DnsSettings(context: Context, profile: Long = ProfileStore(context).active) {
    private val preferences = context.profilePreferences("dns", profile)

    /** IP addresses separated by commas. Empty means automatic. */
    var servers: String
        get() = preferences.getString(SERVERS, null).orEmpty()
        set(value) = preferences.edit { putString(SERVERS, value) }

    private companion object {
        const val SERVERS = "servers"
    }
}
