package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** A set of settings: the selected tunnel, routes, rules and DNS servers. An empty name means "Default". */
data class Profile(val id: Long, val name: String)

/** Whether a Wi-Fi keeps out those who do not know its password. */
enum class WifiSecurity { PROTECTED, UNPROTECTED, UNKNOWN }

/** The network the phone is in. */
sealed interface Place {
    /** The [name] is null if Android does not reveal it. */
    data class Wifi(val name: String?, val security: WifiSecurity) : Place

    /** Mobile data, or anything else that is not Wi-Fi. */
    data object Mobile : Place
}

/** Which profile belongs to which Wi-Fi. */
data class Assignments(val wifis: Map<String, Long>) {
    /**
     * Everywhere but in the known Wi-Fis, that is the default profile.
     *
     * Anyone can set up an open Wi-Fi with the name of a known one. That must not lead to
     * a profile that may send traffic past the tunnel, so the name only counts if the
     * Wi-Fi is protected. A copy then needs the same password, or the phone does not join.
     */
    fun profileFor(place: Place): Long = (place as? Place.Wifi)
        ?.takeIf { it.security == WifiSecurity.PROTECTED }
        ?.let { wifis[it.name] }
        ?: ProfileStore.DEFAULT_PROFILE
}

/** The profiles, and when to use them. Tunnels themselves are the same in all profiles. */
class ProfileStore(context: Context) {
    private val context = context.applicationContext
    private val preferences = context.getSharedPreferences("profiles", Context.MODE_PRIVATE)

    val profiles: List<Profile>
        get() = decodeProfiles(preferences.getString(PROFILES, null).orEmpty())

    /** The profile in use. */
    var active: Long
        get() = preferences.getLong(ACTIVE, DEFAULT_PROFILE)
        set(id) = change { putLong(ACTIVE, id) }

    /** Whether the network decides about the profile. */
    var automatic: Boolean
        get() = preferences.getBoolean(AUTOMATIC, false)
        set(value) = change { putBoolean(AUTOMATIC, value) }

    val assignments: Assignments
        get() = Assignments(
            wifis = preferences.all.entries
                .filter { it.key.startsWith(WIFI) }
                .associate { (key, id) -> key.removePrefix(WIFI) to id as Long },
        )

    /** Uses the profile [id] in the Wi-Fi [name], or forgets the Wi-Fi if it is null. */
    fun assignWifi(name: String, id: Long?) = change { if (id == null) remove(WIFI + name) else putLong(WIFI + name, id) }

    /** Adds a profile that starts with the settings of the active one. */
    fun add(name: String): Long {
        // IDs are not used twice, because assignments and open screens may still know the old one.
        val id = preferences.getLong(LAST_ID, DEFAULT_PROFILE) + 1
        val source = active
        for (settings in listOf("rules", "routes", "dns")) {
            context.profilePreferences(settings, source).copyTo(context.profilePreferences(settings, id))
        }
        TunnelStore(context, id).selected = TunnelStore(context, source).selected
        change {
            putLong(LAST_ID, id)
            putString(PROFILES, encodeProfiles(profiles + Profile(id, name)))
        }
        return id
    }

    fun rename(id: Long, name: String) = change {
        putString(PROFILES, encodeProfiles(profiles.map { if (it.id == id) it.copy(name = name) else it }))
    }

    /** Removes a profile. The default one takes its place everywhere and cannot be removed. */
    fun delete(id: Long) {
        require(id != DEFAULT_PROFILE)
        change {
            putString(PROFILES, encodeProfiles(profiles.filter { it.id != id }))
            // Its Wi-Fis are forgotten.
            for ((key, value) in preferences.all) {
                if (value == id && key.startsWith(WIFI)) remove(key)
                if (value == id && key == ACTIVE) putLong(key, DEFAULT_PROFILE)
            }
        }
        for (settings in listOf("rules", "routes", "dns", "selection")) {
            context.deleteSharedPreferences(profileFile(settings, id))
        }
    }

    private fun change(edit: SharedPreferences.Editor.() -> Unit) {
        preferences.edit(commit = true, action = edit)
        mutableVersion.value++
    }

    companion object {
        /** Always exists. Its settings are in the files from before there were profiles. */
        const val DEFAULT_PROFILE = 1L

        private const val PROFILES = "profiles"
        private const val ACTIVE = "active"
        private const val AUTOMATIC = "automatic"
        private const val LAST_ID = "lastId"
        private const val WIFI = "wifi:"

        private val mutableVersion = MutableStateFlow(0)

        /** Changes whenever anything in the store does, so that the UI can follow. */
        val version: StateFlow<Int> = mutableVersion.asStateFlow()
    }
}

/** The file for one kind of [settings] in a profile. */
internal fun profileFile(settings: String, profile: Long) =
    if (profile == ProfileStore.DEFAULT_PROFILE) settings else "$settings-$profile"

internal fun Context.profilePreferences(settings: String, profile: Long): SharedPreferences =
    getSharedPreferences(profileFile(settings, profile), Context.MODE_PRIVATE)

private fun SharedPreferences.copyTo(target: SharedPreferences) = target.edit(commit = true) {
    clear()
    for ((key, value) in all) {
        when (value) {
            is Boolean -> putBoolean(key, value)
            is String -> putString(key, value)
            else -> error("unexpected type of $key")
        }
    }
}

// One profile per line: ID and name, separated by a tab.
internal fun encodeProfiles(profiles: List<Profile>): String = profiles.joinToString("\n") {
    "${it.id}\t${it.name.replace(Regex("\\p{C}+"), " ").trim()}"
}

/** Always contains the default profile, even if nothing is stored yet. */
internal fun decodeProfiles(text: String): List<Profile> {
    val profiles = text.lines().mapNotNull { line ->
        line.substringBefore('\t').toLongOrNull()?.let { Profile(it, line.substringAfter('\t', "")) }
    }
    val hasDefault = profiles.any { it.id == ProfileStore.DEFAULT_PROFILE }
    return if (hasDefault) profiles else listOf(Profile(ProfileStore.DEFAULT_PROFILE, "")) + profiles
}
