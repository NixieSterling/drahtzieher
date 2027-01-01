package io.github.nixiesterling.drahtzieher.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.location.LocationManager
import android.net.IpPrefix
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.core.content.ContextCompat
import io.github.nixiesterling.drahtzieher.MainActivity
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Engine
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.DnsSettings
import io.github.nixiesterling.drahtzieher.data.FilterSettings
import io.github.nixiesterling.drahtzieher.data.Place
import io.github.nixiesterling.drahtzieher.data.ProfileStore
import io.github.nixiesterling.drahtzieher.data.RuleStore
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import java.net.InetAddress

/** Receives the traffic of all apps from Android and hands it to the Go core. */
class TrafficService : VpnService() {
    private var engine: Engine? = null
    private var watcher: PlaceWatcher? = null
    private val timer = Handler(Looper.getMainLooper())
    private val updateLists = object : Runnable {
        override fun run() {
            DnsFilter.updateIfDue(this@TrafficService)
            timer.postDelayed(this, UPDATE_CHECK_INTERVAL)
        }
    }

    // A newly installed app gets a new UID, so its old rule has to be matched again.
    private val installations = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = VpnState.applyRules(context)
    }

    // The name of the Wi-Fi appears or disappears with it, but Android only tells
    // the name to those who ask again.
    private val locationSwitch = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (ProfileStore(context).automatic) VpnState.restart(context)
        }
    }

    override fun onCreate() {
        super.onCreate()
        val filter = IntentFilter(Intent.ACTION_PACKAGE_ADDED).apply { addDataScheme("package") }
        ContextCompat.registerReceiver(this, installations, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
        ContextCompat.registerReceiver(
            this, locationSwitch, IntentFilter(LocationManager.MODE_CHANGED_ACTION), ContextCompat.RECEIVER_NOT_EXPORTED,
        )
    }

    // Android also starts the service itself, for "always-on VPN" or after the
    // process was killed. Those intents have no action of ours or are null.
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            shutDown(VpnState.Off)
            return START_NOT_STICKY
        }
        return if (tryToStart()) START_STICKY else START_NOT_STICKY
    }

    private fun tryToStart(): Boolean = try {
        startForeground(NOTIFICATION_ID, notification())
        start()
        true
    } catch (e: Exception) {
        Log.e(TAG, "Could not start", e)
        shutDown(VpnState.Failed(e.message ?: e.javaClass.simpleName))
        false
    }

    /** Starts the selected tunnel and all others that are needed. Replaces a running core without a gap. */
    private fun start() {
        val store = TunnelStore(this)
        val tunnel = store.selected
        val rules = RuleStore(this)
        val others = store.needed().filter { it != tunnel }.sorted()
        val setup = store.setup(listOfNotNull(tunnel) + others)
        setup.awaitFilter = FilterSettings(this).enabled

        val builder = Builder()
            .setSession(getString(R.string.app_name))
            .setMtu(Mobile.MTU.toInt())
            .addAddress(Mobile.AddressV4, Mobile.PrefixV4.toInt())
            .addAddress(Mobile.AddressV6, Mobile.PrefixV6.toInt())
            .addRoute("0.0.0.0", 0)
            .addRoute("::", 0)
            .addDnsServer(Mobile.DNSAddress)
            // Our own connections must bypass the VPN, or they would run in circles.
            .addDisallowedApplication(packageName)
            .setMetered(false)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            // Multicast finds devices in the Wi-Fi, such as TVs and printers.
            builder.excludeRoute(IpPrefix(InetAddress.getByName("224.0.0.0"), 4))
            builder.excludeRoute(IpPrefix(InetAddress.getByName("ff00::"), 8))
        }
        val device = checkNotNull(builder.establish()) { getString(R.string.not_prepared) }

        val engine = Mobile.start(device.detachFd(), setup, rules.toCore(), ConnectionOwner(this))
        engine.setCustomDNS(DnsSettings(this).servers)
        DnsFilter.apply(this, engine)
        CaptureSession.current.value?.let { engine.setCapture(it.capture) }
        stopCore()
        this.engine = engine
        followNetwork(engine)
        VpnState.set(VpnState.On(engine, tunnel, others))
        // The tunnel needs a moment before the first download can work.
        timer.postDelayed(updateLists, FIRST_UPDATE_CHECK)
    }

    /** Keeps the core informed about the current network and its DNS servers. */
    private fun followNetwork(engine: Engine) {
        watcher = PlaceWatcher(
            this,
            onPlace = ::enter,
            onSwitch = engine::networkChanged,
            onLinkProperties = { properties ->
                val servers = properties.dnsServers
                    .filterNot { it.isLinkLocalAddress }
                    .mapNotNull { it.hostAddress }
                runCatching { engine.setNetworkDNS(servers.joinToString(",")) }
                    .onFailure { Log.w(TAG, "Ignored DNS servers", it) }
            },
        )
    }

    /** Switches to the profile for the current network, if the user wants that. */
    private fun enter(place: Place) {
        VpnState.enter(place)
        watcher?.let { DnsFilter.networkChanged(this, it.metered) }
        val store = ProfileStore(this)
        if (!store.automatic) return
        val profile = store.assignments.profileFor(place)
        if (profile == store.active) return
        store.active = profile
        tryToStart()
    }

    private fun stopCore() {
        timer.removeCallbacks(updateLists)
        DnsFilter.networkChanged(this, null)
        watcher?.stop()
        watcher = null
        engine?.stop()
        engine = null
    }

    private fun shutDown(state: VpnState) {
        CaptureSession.stop()
        stopCore()
        VpnState.set(state)
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    /** The user switched the VPN off in the settings or started another one. */
    override fun onRevoke() = shutDown(VpnState.Off)

    override fun onDestroy() {
        unregisterReceiver(installations)
        unregisterReceiver(locationSwitch)
        if (engine != null) shutDown(VpnState.Off)
        super.onDestroy()
    }

    private fun notification(): Notification {
        getSystemService(NotificationManager::class.java).createNotificationChannel(
            NotificationChannel(CHANNEL_ID, getString(R.string.notification_channel), NotificationManager.IMPORTANCE_LOW),
        )
        val open = PendingIntent.getActivity(
            this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE,
        )
        val stop = PendingIntent.getService(this, 0, stopIntent(this), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_launcher_foreground)
            .setContentText(getString(R.string.notification_text))
            .setContentIntent(open)
            .setOngoing(true)
            .addAction(Notification.Action.Builder(null, getString(R.string.stop), stop).build())
            .build()
    }

    companion object {
        private const val TAG = "TrafficService"
        private const val ACTION_STOP = "io.github.nixiesterling.drahtzieher.STOP"
        private const val CHANNEL_ID = "vpn"
        private const val NOTIFICATION_ID = 1
        private const val FIRST_UPDATE_CHECK = 10_000L
        private const val UPDATE_CHECK_INTERVAL = 60 * 60 * 1000L

        fun startIntent(context: Context) = Intent(context, TrafficService::class.java)

        fun stopIntent(context: Context) = startIntent(context).setAction(ACTION_STOP)
    }
}
