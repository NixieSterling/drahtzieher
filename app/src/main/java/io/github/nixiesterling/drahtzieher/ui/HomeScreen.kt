package io.github.nixiesterling.drahtzieher.ui

import android.Manifest
import android.app.Activity
import android.net.VpnService
import android.os.Build
import android.text.format.Formatter
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.RequestPermission
import androidx.activity.result.contract.ActivityResultContracts.StartActivityForResult
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Engine
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.vpn.TrafficService
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import kotlinx.coroutines.delay

@Composable
fun HomeScreen() {
    val context = LocalContext.current
    val state by VpnState.current.collectAsState()
    var denied by remember { mutableStateOf(false) }

    val vpnPermission = rememberLauncherForActivityResult(StartActivityForResult()) { result ->
        denied = result.resultCode != Activity.RESULT_OK
        if (!denied) context.startForegroundService(TrafficService.startIntent(context))
    }
    fun start() {
        denied = false
        // Returns null if the user has already agreed.
        val request = VpnService.prepare(context)
        if (request != null) vpnPermission.launch(request)
        else context.startForegroundService(TrafficService.startIntent(context))
    }
    // The VPN also works without notifications, so the answer does not matter.
    val notificationPermission = rememberLauncherForActivityResult(RequestPermission()) { start() }

    Surface(modifier = Modifier.fillMaxSize()) {
        Column(
            modifier = Modifier.safeDrawingPadding().padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(stringResource(R.string.app_name), style = MaterialTheme.typography.headlineLarge)
            Text(statusText(state, denied), textAlign = TextAlign.Center)

            val on = state as? VpnState.On
            if (on != null) {
                Counters(on.engine)
                Button(onClick = { context.startService(TrafficService.stopIntent(context)) }) {
                    Text(stringResource(R.string.stop))
                }
            } else {
                Button(onClick = {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
                    } else {
                        start()
                    }
                }) {
                    Text(stringResource(R.string.start))
                }
            }
            Text(
                stringResource(R.string.core_version, Mobile.version()),
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

@Composable
private fun statusText(state: VpnState, denied: Boolean): String = when (state) {
    is VpnState.On -> stringResource(R.string.status_on)
    is VpnState.Failed -> stringResource(R.string.status_failed, state.reason)
    VpnState.Off -> stringResource(if (denied) R.string.permission_denied else R.string.status_off)
}

@Composable
private fun Counters(engine: Engine) {
    val context = LocalContext.current
    val stats by produceState(engine.stats(), engine) {
        while (true) {
            delay(1000)
            value = engine.stats()
        }
    }
    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Counter(
            stringResource(R.string.connections),
            stringResource(R.string.connections_value, stats.active, stats.total),
        )
        Counter(stringResource(R.string.sent), Formatter.formatShortFileSize(context, stats.sent))
        Counter(stringResource(R.string.received), Formatter.formatShortFileSize(context, stats.received))
    }
}

@Composable
private fun Counter(label: String, value: String) {
    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
        Text(label)
        Text(value)
    }
}
