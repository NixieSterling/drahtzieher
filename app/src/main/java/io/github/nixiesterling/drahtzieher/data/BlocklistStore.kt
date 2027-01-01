package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import androidx.core.content.edit
import java.io.File
import java.security.MessageDigest

/** A list of domains to block. Only one list of the same [kind] is useful, except for [Kind.CUSTOM]. */
data class BlocklistSource(val id: String, val name: String, val url: String, val kind: Kind) {
    enum class Kind { LEVEL, THREATS, BYPASS, CUSTOM }
}

/** When lists are downloaded without the user asking for it. */
enum class UpdateMode { UNMETERED, ALWAYS, NEVER }

/** What is known about the file of a list. Times are in milliseconds since 1970, or 0. */
data class BlocklistStatus(val entries: Long, val checked: Long, val error: String?)

/** The available lists and their files. All profiles share them. */
class BlocklistStore(context: Context) {
    private val preferences = context.getSharedPreferences("blocklists", Context.MODE_PRIVATE)
    private val directory = File(context.filesDir, "blocklists")

    val sources: List<BlocklistSource> get() = catalog + preferences.lines(CUSTOM).map(::customSource)

    var updates: UpdateMode
        get() = UpdateMode.entries.find { it.name == preferences.getString(UPDATES, null) } ?: UpdateMode.UNMETERED
        set(value) = preferences.edit { putString(UPDATES, value.name) }

    /** Adds the list at [url] and returns its ID. */
    fun addCustom(url: String): String {
        preferences.edit { putLines(CUSTOM, (preferences.lines(CUSTOM) + url).distinct()) }
        return customSource(url).id
    }

    fun removeCustom(source: BlocklistSource) {
        file(source).delete()
        preferences.edit {
            putLines(CUSTOM, preferences.lines(CUSTOM) - source.url)
            for (key in listOf(ENTRIES, CHECKED, ETAG, ERROR)) remove(key + source.id)
        }
    }

    fun file(source: BlocklistSource): File {
        directory.mkdirs()
        return File(directory, source.id)
    }

    fun status(source: BlocklistSource): BlocklistStatus {
        val exists = file(source).exists()
        return BlocklistStatus(
            entries = if (exists) preferences.getLong(ENTRIES + source.id, 0) else 0,
            checked = if (exists) preferences.getLong(CHECKED + source.id, 0) else 0,
            error = preferences.getString(ERROR + source.id, null),
        )
    }

    fun etag(source: BlocklistSource): String = preferences.getString(ETAG + source.id, null).orEmpty()

    /** Remembers a successful download, even if there was nothing new. */
    fun downloaded(source: BlocklistSource, etag: String, now: Long) = preferences.edit {
        putLong(CHECKED + source.id, now)
        putString(ETAG + source.id, etag)
        remove(ERROR + source.id)
    }

    fun loaded(source: BlocklistSource, entries: Long) = preferences.edit { putLong(ENTRIES + source.id, entries) }

    fun failed(source: BlocklistSource, reason: String) = preferences.edit { putString(ERROR + source.id, reason) }

    companion object {
        private const val CUSTOM = "custom"
        private const val UPDATES = "updates"
        private const val ENTRIES = "entries:"
        private const val CHECKED = "checked:"
        private const val ETAG = "etag:"
        private const val ERROR = "error:"

        /** Recommended by the author of the lists. */
        const val RECOMMENDED = "pro"

        // https://github.com/hagezi/dns-blocklists. The names are theirs, so they are not translated.
        private val catalog = listOf(
            hagezi("light", "Light", BlocklistSource.Kind.LEVEL),
            hagezi("multi", "Normal", BlocklistSource.Kind.LEVEL),
            hagezi(RECOMMENDED, "Pro", BlocklistSource.Kind.LEVEL),
            hagezi("pro.plus", "Pro++", BlocklistSource.Kind.LEVEL),
            hagezi("ultimate", "Ultimate", BlocklistSource.Kind.LEVEL),
            hagezi("tif.mini", "Threat Intelligence mini", BlocklistSource.Kind.THREATS),
            hagezi("tif.medium", "Threat Intelligence medium", BlocklistSource.Kind.THREATS),
            hagezi("tif", "Threat Intelligence full", BlocklistSource.Kind.THREATS),
            hagezi("doh-vpn-proxy-bypass", "DoH/VPN/Tor/Proxy Bypass", BlocklistSource.Kind.BYPASS),
        )

        private fun hagezi(file: String, name: String, kind: BlocklistSource.Kind) = BlocklistSource(
            file, name, "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/$file-onlydomains.txt", kind,
        )
    }
}

/** The ID is also the name of the file, so it must not contain the address itself. */
internal fun customSource(url: String): BlocklistSource {
    val hash = MessageDigest.getInstance("SHA-256").digest(url.toByteArray())
    val id = "custom-" + hash.take(16).joinToString("") { "%02x".format(it) }
    return BlocklistSource(id, url.substringAfter("://"), url, BlocklistSource.Kind.CUSTOM)
}

/** Whether a list that was last [checked] then should be downloaded [now] without being asked. */
internal fun updateIsDue(mode: UpdateMode, metered: Boolean, checked: Long, now: Long): Boolean {
    val allowed = mode == UpdateMode.ALWAYS || mode == UpdateMode.UNMETERED && !metered
    // The clock may have been wrong, so a time in the future does not count.
    return allowed && (now - checked >= UPDATE_INTERVAL || checked > now)
}

private const val UPDATE_INTERVAL = 24 * 60 * 60 * 1000L
