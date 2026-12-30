package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import androidx.core.content.edit

/** The DNS servers chosen by the user. */
class DnsSettings(context: Context) {
    private val preferences = context.getSharedPreferences("dns", Context.MODE_PRIVATE)

    /** IP addresses separated by commas. Empty means automatic. */
    var servers: String
        get() = preferences.getString(SERVERS, null).orEmpty()
        set(value) = preferences.edit { putString(SERVERS, value) }

    private companion object {
        const val SERVERS = "servers"
    }
}
