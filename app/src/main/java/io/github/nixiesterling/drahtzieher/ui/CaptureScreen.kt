package io.github.nixiesterling.drahtzieher.ui

import android.content.Context
import android.content.Intent
import android.text.format.Formatter
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.CreateDocument
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.CaptureStatus
import io.github.nixiesterling.drahtzieher.data.CaptureStore
import io.github.nixiesterling.drahtzieher.data.IpFilter
import io.github.nixiesterling.drahtzieher.vpn.CaptureSession
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

private const val PCAP_TYPE = "application/vnd.tcpdump.pcap"

/** Switches the packet capture on and off and offers the recorded files. */
@Composable
fun CaptureScreen(modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val store = remember { CaptureStore(context) }
    val vpn by VpnState.current.collectAsState()
    val session by CaptureSession.current.collectAsState()
    var filter by rememberSaveable { mutableStateOf(IpFilter.ALL) }
    var error by remember { mutableStateOf<String?>(null) }
    val on = vpn as? VpnState.On

    Column(
        modifier = modifier.verticalScroll(rememberScrollState()).padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Text(stringResource(R.string.capture_title), style = MaterialTheme.typography.headlineMedium)
        Row(
            modifier = Modifier.fillMaxWidth().toggleable(
                value = session != null,
                enabled = on != null,
                role = Role.Switch,
                onValueChange = { start ->
                    error = runCatching {
                        if (start && on != null) CaptureSession.start(on, store.newFile(filter), filter)
                        else CaptureSession.stop()
                    }.exceptionOrNull()?.message
                },
            ),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(stringResource(R.string.capture_switch))
            Switch(checked = session != null, onCheckedChange = null, enabled = on != null)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for ((option, label) in filterLabels) {
                FilterChip(
                    selected = filter == option,
                    onClick = { filter = option },
                    // The filter belongs to the file, so it is fixed while recording.
                    enabled = session == null,
                    label = { Text(stringResource(label)) },
                )
            }
        }
        when (val running = session) {
            null -> Text(
                stringResource(if (on == null) R.string.capture_needs_vpn else R.string.capture_hint),
                style = MaterialTheme.typography.bodySmall,
            )
            else -> Recording(running)
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }

        HorizontalDivider()
        Recordings(store, session)
    }
}

private val filterLabels = listOf(
    IpFilter.ALL to R.string.filter_all,
    IpFilter.V4 to R.string.filter_v4,
    IpFilter.V6 to R.string.filter_v6,
)

@Composable
private fun Recording(session: CaptureSession) {
    val context = LocalContext.current
    val status: CaptureStatus by key(session) {
        produceState(session.capture.status()) {
            while (true) {
                delay(1000)
                value = session.capture.status()
            }
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Counter(stringResource(R.string.packets_v4), "%,d".format(status.packetsV4))
        Counter(stringResource(R.string.packets_v6), "%,d".format(status.packetsV6))
        Counter(stringResource(R.string.file_size), Formatter.formatShortFileSize(context, status.size))
        val problem = when {
            status.full -> stringResource(R.string.capture_full)
            status.error.isNotEmpty() -> stringResource(R.string.capture_failed, status.error)
            else -> null
        }
        problem?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    }
}

@Composable
private fun Recordings(store: CaptureStore, session: CaptureSession?) {
    val context = LocalContext.current
    val resources = LocalResources.current
    val scope = rememberCoroutineScope()
    var files by remember(session) { mutableStateOf(store.list()) }
    var saving by rememberSaveable { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }

    val saver = rememberLauncherForActivityResult(CreateDocument(PCAP_TYPE)) { target ->
        val file = files.find { it.name == saving }
        if (target != null && file != null) {
            scope.launch {
                error = withContext(Dispatchers.IO) {
                    runCatching {
                        checkNotNull(context.contentResolver.openOutputStream(target)).use { out ->
                            file.inputStream().use { it.copyTo(out) }
                        }
                    }.exceptionOrNull()?.let { resources.getString(R.string.save_failed, it.message) }
                }
            }
        }
    }

    Text(stringResource(R.string.recordings), style = MaterialTheme.typography.titleMedium)
    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    val finished = files.filter { it != session?.file }
    if (finished.isEmpty()) Text(stringResource(R.string.no_recordings), style = MaterialTheme.typography.bodySmall)
    for (file in finished) {
        Column {
            Text(file.name)
            Text(
                Formatter.formatShortFileSize(context, file.length()),
                style = MaterialTheme.typography.bodySmall,
            )
            Row {
                TextButton(onClick = { context.share(file) }) { Text(stringResource(R.string.share)) }
                TextButton(onClick = {
                    saving = file.name
                    saver.launch(file.name)
                }) { Text(stringResource(R.string.save)) }
                TextButton(onClick = {
                    file.delete()
                    files = store.list()
                }) { Text(stringResource(R.string.delete)) }
            }
        }
    }
}

private fun Context.share(file: File) {
    val uri = FileProvider.getUriForFile(this, "$packageName.captures", file)
    val send = Intent(Intent.ACTION_SEND)
        .setType(PCAP_TYPE)
        .putExtra(Intent.EXTRA_STREAM, uri)
        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    startActivity(Intent.createChooser(send, file.name))
}
