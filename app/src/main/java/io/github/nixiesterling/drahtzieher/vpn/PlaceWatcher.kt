package io.github.nixiesterling.drahtzieher.vpn

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.location.LocationManager
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.wifi.WifiInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.annotation.RequiresApi
import io.github.nixiesterling.drahtzieher.data.Place
import io.github.nixiesterling.drahtzieher.data.WifiSecurity

/**
 * Follows the best network that is not a VPN, until [stop] is called. All calls
 * come from the main thread.
 */
class PlaceWatcher(
    private val context: Context,
    private val onPlace: (Place) -> Unit,
    private val onSwitch: () -> Unit = {},
    private val onLinkProperties: (LinkProperties) -> Unit = {},
) {
    private val manager = context.getSystemService(ConnectivityManager::class.java)
    private var current: Network? = null

    /** Whether the network may cost money by the amount of data. */
    var metered = true
        private set

    private val callback =
        // Without the flag, Android removes the name of the Wi-Fi.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            object : ConnectivityManager.NetworkCallback(FLAG_INCLUDE_LOCATION_INFO) {
                override fun onAvailable(network: Network) = available(network)
                override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) = changed(capabilities)
                override fun onLinkPropertiesChanged(network: Network, properties: LinkProperties) = onLinkProperties(properties)
            }
        } else {
            object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) = available(network)
                override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) = changed(capabilities)
                override fun onLinkPropertiesChanged(network: Network, properties: LinkProperties) = onLinkProperties(properties)
            }
        }

    init {
        // The default network can be our own VPN, even though this app bypasses it.
        // So ask explicitly for the best network that is not a VPN.
        val request = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        val handler = Handler(Looper.getMainLooper())
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            manager.registerBestMatchingNetworkCallback(request, callback, handler)
        } else {
            manager.requestNetwork(request, callback, handler)
        }
    }

    fun stop() = manager.unregisterNetworkCallback(callback)

    private fun available(network: Network) {
        if (current != null && current != network) onSwitch()
        current = network
    }

    private fun changed(capabilities: NetworkCapabilities) {
        metered = !capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
        onPlace(place(capabilities))
    }

    private fun place(capabilities: NetworkCapabilities): Place {
        if (!capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) return Place.Mobile
        // With a lesser permission, the name would come and go with the app on the screen.
        if (wifiNameProblem(context) != null) return Place.Wifi(null, WifiSecurity.UNKNOWN)
        val info = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            capabilities.transportInfo as? WifiInfo
        } else {
            @Suppress("DEPRECATION") // The replacement needs Android 12.
            context.applicationContext.getSystemService(WifiManager::class.java).connectionInfo
        }
        // Older versions do not tell how the current Wi-Fi is protected.
        val security = if (info != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            wifiSecurity(info.currentSecurityType)
        } else {
            WifiSecurity.UNKNOWN
        }
        return Place.Wifi(cleanWifiName(info?.ssid), security)
    }
}

/** Removes the quotes Android puts around names. Returns null if there is no name. */
internal fun cleanWifiName(ssid: String?): String? =
    ssid?.removeSurrounding("\"")?.takeUnless { it.isEmpty() || it == "<unknown ssid>" }

/** Everything that is not known to be secure counts as unprotected. */
@RequiresApi(Build.VERSION_CODES.S)
internal fun wifiSecurity(type: Int): WifiSecurity = when (type) {
    WifiInfo.SECURITY_TYPE_PSK,
    WifiInfo.SECURITY_TYPE_SAE,
    WifiInfo.SECURITY_TYPE_EAP,
    WifiInfo.SECURITY_TYPE_EAP_WPA3_ENTERPRISE,
    WifiInfo.SECURITY_TYPE_EAP_WPA3_ENTERPRISE_192_BIT,
    WifiInfo.SECURITY_TYPE_WAPI_PSK,
    WifiInfo.SECURITY_TYPE_WAPI_CERT,
    -> WifiSecurity.PROTECTED
    WifiInfo.SECURITY_TYPE_UNKNOWN -> WifiSecurity.UNKNOWN
    // Also OWE, which encrypts but lets everyone in, and WEP, which is broken.
    else -> WifiSecurity.UNPROTECTED
}

/** Why Android hides the name of the Wi-Fi. */
enum class WifiNameProblem { NO_LOCATION, NOT_IN_BACKGROUND, LOCATION_OFF }

/** Returns null if this app can read the name of the Wi-Fi at any time. */
fun wifiNameProblem(context: Context): WifiNameProblem? {
    fun allowed(permission: String) = context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED
    return when {
        !allowed(Manifest.permission.ACCESS_FINE_LOCATION) -> WifiNameProblem.NO_LOCATION
        !allowed(Manifest.permission.ACCESS_BACKGROUND_LOCATION) -> WifiNameProblem.NOT_IN_BACKGROUND
        !context.getSystemService(LocationManager::class.java).isLocationEnabled -> WifiNameProblem.LOCATION_OFF
        else -> null
    }
}
