package io.github.nixiesterling.drahtzieher.vpn

import android.content.Context
import android.net.ConnectivityManager
import android.os.Process
import io.github.nixiesterling.drahtzieher.core.mobile.OwnerLookup
import java.net.InetAddress
import java.net.InetSocketAddress

/** Asks Android which app a connection belongs to. Only the active VPN app may do that. */
class ConnectionOwner(context: Context) : OwnerLookup {
    private val manager = context.getSystemService(ConnectivityManager::class.java)

    // The core calls this from its own threads. An exception would end the app.
    override fun owner(protocol: Int, localIP: String, localPort: Int, remoteIP: String, remotePort: Int): Int =
        runCatching {
            manager.getConnectionOwnerUid(protocol, address(localIP, localPort), address(remoteIP, remotePort))
        }.getOrDefault(Process.INVALID_UID)

    // The core only passes IP addresses, so this never looks up a name.
    private fun address(ip: String, port: Int) = InetSocketAddress(InetAddress.getByName(ip), port)
}
