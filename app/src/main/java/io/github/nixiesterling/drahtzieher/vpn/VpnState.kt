package io.github.nixiesterling.drahtzieher.vpn

import io.github.nixiesterling.drahtzieher.core.mobile.Engine
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

sealed interface VpnState {
    data object Off : VpnState

    /**
     * [tunnel] is null if everything goes direct.
     *
     * Deliberately not a data class: gomobile considers all engines equal, so the
     * UI would keep showing the old one after switching tunnels.
     */
    class On(val engine: Engine, val tunnel: String?) : VpnState

    data class Failed(val reason: String) : VpnState

    companion object {
        private val mutable = MutableStateFlow<VpnState>(Off)

        /** What the service is doing right now. Service and UI share one process. */
        val current: StateFlow<VpnState> = mutable.asStateFlow()

        internal fun set(state: VpnState) {
            mutable.value = state
        }
    }
}
