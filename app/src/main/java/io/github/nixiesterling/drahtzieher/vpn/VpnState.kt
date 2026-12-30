package io.github.nixiesterling.drahtzieher.vpn

import android.content.Context
import io.github.nixiesterling.drahtzieher.core.mobile.Engine
import io.github.nixiesterling.drahtzieher.data.Place
import io.github.nixiesterling.drahtzieher.data.RuleStore
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

sealed interface VpnState {
    data object Off : VpnState

    /**
     * [tunnel] takes everything without a rule. It is null if that goes direct.
     * [others] are the tunnels that routes, app rules or other tunnels use.
     *
     * Deliberately not a data class: gomobile considers all engines equal, so the
     * UI would keep showing the old one after switching tunnels.
     */
    class On(val engine: Engine, val tunnel: String?, val others: List<String>) : VpnState

    data class Failed(val reason: String) : VpnState

    companion object {
        private val mutable = MutableStateFlow<VpnState>(Off)

        /** What the service is doing right now. Service and UI share one process. */
        val current: StateFlow<VpnState> = mutable.asStateFlow()

        private val mutablePlace = MutableStateFlow<Place?>(null)

        /** The network the running VPN uses, or null if it is off. */
        val place: StateFlow<Place?> = mutablePlace.asStateFlow()

        internal fun enter(place: Place) {
            mutablePlace.value = place
        }

        /** Makes changed rules take effect, if the VPN is running. */
        fun applyRules(context: Context) {
            val on = mutable.value as? On ?: return
            val rules = RuleStore(context)
            val missing = TunnelStore(context).needed().filter { it != on.tunnel && it !in on.others }
            // A new tunnel needs a new core. A superfluous one stays until the next start.
            if (missing.isEmpty()) on.engine.setRules(rules.toCore()) else restart(context)
        }

        /** Must be called after the configuration of the tunnel [name] has changed. */
        fun tunnelChanged(context: Context, name: String) {
            val on = mutable.value as? On ?: return
            if (name == on.tunnel || name in on.others || name in TunnelStore(context).needed()) restart(context)
        }

        /** Replaces the running core. */
        fun restart(context: Context) {
            if (mutable.value is On) context.startForegroundService(TrafficService.startIntent(context))
        }

        internal fun set(state: VpnState) {
            mutable.value = state
            if (state !is On) mutablePlace.value = null
        }
    }
}
