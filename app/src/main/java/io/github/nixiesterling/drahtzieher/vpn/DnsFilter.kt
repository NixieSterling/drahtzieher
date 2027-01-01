package io.github.nixiesterling.drahtzieher.vpn

import android.content.Context
import android.util.Log
import io.github.nixiesterling.drahtzieher.core.mobile.Blocklist
import io.github.nixiesterling.drahtzieher.core.mobile.Engine
import io.github.nixiesterling.drahtzieher.core.mobile.Filter
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.BlocklistSource
import io.github.nixiesterling.drahtzieher.data.BlocklistStore
import io.github.nixiesterling.drahtzieher.data.FilterSettings
import io.github.nixiesterling.drahtzieher.data.updateIsDue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** Loads blocklists into the core and keeps them up to date. */
object DnsFilter {
    /** [version] grows whenever the status of a list may have changed. */
    data class State(val downloading: Boolean = false, val version: Int = 0)

    private const val TAG = "DnsFilter"

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val loading = Mutex()
    private val downloading = Mutex()

    private class Loaded(val modified: Long, val list: Blocklist)

    // Large lists take a moment to read, so they stay in memory when the core is replaced.
    private val cache = mutableMapOf<String, Loaded>()

    private val mutable = MutableStateFlow(State())
    val state: StateFlow<State> = mutable.asStateFlow()

    /** Whether the current network costs money by the amount of data, or null while the VPN is off. */
    var metered: Boolean? = null
        private set

    /** Must be called when the VPN starts, stops or changes the network. */
    fun networkChanged(context: Context, metered: Boolean?) {
        val better = this.metered == true && metered == false
        this.metered = metered
        if (better) updateIfDue(context)
    }

    /** Must be called after the user has changed the settings. */
    fun changed(context: Context) {
        apply(context)
        updateIfDue(context)
    }

    /** Makes the settings of the active profile take effect in the running core. */
    fun apply(context: Context, engine: Engine? = runningEngine()) {
        val app = context.applicationContext
        scope.launch { load(app, engine) }
    }

    /** Downloads the lists in use, if it is time for that and the VPN is on. */
    fun updateIfDue(context: Context) {
        val metered = metered ?: return
        val app = context.applicationContext
        val store = BlocklistStore(app)
        val now = System.currentTimeMillis()
        val due = inUse(app, store).filter { updateIsDue(store.updates, metered, store.status(it).checked, now) }
        if (due.isNotEmpty()) scope.launch { download(app, due) }
    }

    /** Downloads all lists in use because the user wants it. */
    fun updateNow(context: Context) {
        val app = context.applicationContext
        scope.launch { download(app, inUse(app, BlocklistStore(app))) }
    }

    private fun runningEngine() = (VpnState.current.value as? VpnState.On)?.engine

    private fun inUse(context: Context, store: BlocklistStore): List<BlocklistSource> {
        val settings = FilterSettings(context)
        if (!settings.enabled) return emptyList()
        val ids = settings.lists
        return store.sources.filter { it.id in ids }
    }

    private suspend fun load(context: Context, engine: Engine?) = loading.withLock {
        // The settings are read here, so the last call always applies the latest ones.
        val settings = FilterSettings(context)
        val store = BlocklistStore(context)
        val sources = inUse(context, store)
        cache.keys.retainAll(sources.map { it.id }.toSet())
        val lists = sources.mapNotNull { read(store, it) }
        val filter: Filter? = if (settings.enabled) {
            Mobile.newFilter().also { filter ->
                for (list in lists) filter.addList(list)
                for (domain in settings.blocked) filter.block(domain)
                for (domain in settings.allowed) filter.allow(domain)
            }
        } else {
            null
        }
        engine?.setFilter(filter)
        mutable.update { it.copy(version = it.version + 1) }
    }

    /** Returns null if the list is not there or damaged. Then the others have to do. */
    private fun read(store: BlocklistStore, source: BlocklistSource): Blocklist? {
        val file = store.file(source)
        if (!file.exists()) return null
        val modified = file.lastModified()
        cache[source.id]?.let { if (it.modified == modified) return it.list }
        return runCatching { Mobile.readBlocklist(source.name, file.path) }
            .onSuccess {
                cache[source.id] = Loaded(modified, it)
                store.loaded(source, it.entries)
            }
            .onFailure {
                Log.w(TAG, "Could not read ${source.id}", it)
                store.failed(source, it.message.orEmpty())
            }
            .getOrNull()
    }

    private suspend fun download(context: Context, sources: List<BlocklistSource>) {
        // One download at a time is enough. The running one may have other lists, though.
        downloading.withLock {
            mutable.update { it.copy(downloading = true) }
            try {
                val store = BlocklistStore(context)
                for (source in sources) {
                    val path = store.file(source).path
                    runCatching {
                        val engine = runningEngine()
                        val etag = store.etag(source)
                        if (engine != null) engine.downloadBlocklist(source.url, path, etag)
                        else Mobile.downloadBlocklist(source.url, path, etag)
                    }
                        .onSuccess { store.downloaded(source, it.eTag, System.currentTimeMillis()) }
                        .onFailure {
                            Log.w(TAG, "Could not download ${source.id}", it)
                            store.failed(source, it.message.orEmpty())
                        }
                }
            } finally {
                mutable.update { it.copy(downloading = false) }
            }
        }
        load(context, runningEngine())
    }
}
