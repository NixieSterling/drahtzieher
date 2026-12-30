package io.github.nixiesterling.drahtzieher.vpn

import io.github.nixiesterling.drahtzieher.core.mobile.Capture
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.IpFilter
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.io.File

/**
 * A running packet capture. It continues when the user switches tunnels and ends
 * together with the VPN.
 *
 * Not a data class for the same reason as [VpnState.On].
 */
class CaptureSession private constructor(val capture: Capture, val file: File) {
    companion object {
        private const val SIZE_LIMIT = 100L * 1000 * 1000

        private val mutable = MutableStateFlow<CaptureSession?>(null)

        val current: StateFlow<CaptureSession?> = mutable.asStateFlow()

        fun start(vpn: VpnState.On, file: File, filter: IpFilter) {
            stop()
            val capture = Mobile.startCapture(file.path, filter.version, SIZE_LIMIT)
            vpn.engine.setCapture(capture)
            mutable.value = CaptureSession(capture, file)
        }

        fun stop() {
            val session = mutable.value ?: return
            (VpnState.current.value as? VpnState.On)?.engine?.setCapture(null)
            mutable.value = null
            session.capture.stop()
        }
    }
}
