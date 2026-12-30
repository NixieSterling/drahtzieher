package io.github.nixiesterling.drahtzieher.ui

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.OpenDocument
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.RuleStore
import io.github.nixiesterling.drahtzieher.data.Tunnel
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import io.github.nixiesterling.drahtzieher.data.nameFromEndpoint
import io.github.nixiesterling.drahtzieher.data.nameFromFile
import io.github.nixiesterling.drahtzieher.data.tunnelName
import io.github.nixiesterling.drahtzieher.vpn.VpnState

private const val MAX_CONFIG_SIZE = 64 * 1024

/** Lets the user choose between direct connections and the stored tunnels. */
@Composable
fun TunnelList(store: TunnelStore, onSelectionChanged: () -> Unit) {
    val context = LocalContext.current
    val resources = LocalResources.current
    var tunnels by remember { mutableStateOf(store.list()) }
    var selected by remember { mutableStateOf(store.selected) }
    var error by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf<String?>(null) }
    var draft by remember { mutableStateOf<Draft?>(null) }

    fun select(name: String?) {
        if (name == selected) return
        store.selected = name
        selected = name
        onSelectionChanged()
    }

    /** Opens the editor, so the user can choose a name before anything is stored. */
    fun import(fileName: String?, config: String?) {
        error = try {
            requireNotNull(config) { resources.getString(R.string.file_unreadable) }
            val info = Mobile.parseTunnel(config)
            val name = if (fileName != null) nameFromFile(fileName) else nameFromEndpoint(info.endpoint)
            draft = Draft(original = null, store.unusedName(name), config)
            null
        } catch (e: Exception) {
            resources.getString(R.string.import_failed, e.message)
        }
    }

    fun edit(name: String) {
        error = runCatching { draft = Draft(name, name, store.config(name), store.outer(name)) }
            .exceptionOrNull()?.let { resources.getString(R.string.tunnel_unreadable) }
    }

    /** Returns what is wrong, or null if everything is stored. */
    fun save(original: String?, input: String, config: String, outer: String?, keepCopy: Boolean): String? {
        val name = tunnelName(input)
        if (name != original && store.exists(name)) return resources.getString(R.string.name_taken, name)
        try {
            Mobile.parseTunnel(config) // before the copy, or each attempt would leave one
            if (original != null && keepCopy) {
                val copy = tunnelName(resources.getString(R.string.copy_name, original.take(20)))
                store.save(store.unusedName(copy), store.config(original), outer = store.outer(original))
            }
            store.save(name, config, original, outer)
        } catch (e: Exception) {
            return resources.getString(R.string.tunnel_save_failed, e.message)
        }
        tunnels = store.list()
        draft = null
        if (original != null && original == selected) selected = name
        // Rules may already refer to the name of a new tunnel.
        VpnState.tunnelChanged(context, name)
        return null
    }

    val filePicker = rememberLauncherForActivityResult(OpenDocument()) { uri ->
        if (uri != null) import(context.fileName(uri), context.readText(uri, MAX_CONFIG_SIZE))
    }
    val scanner = rememberLauncherForActivityResult(ScanContract()) { result ->
        // Without contents, the user went back.
        result.contents?.let { import(null, it) }
    }
    val scanPrompt = stringResource(R.string.scan_prompt)

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Column(Modifier.selectableGroup()) {
            Choice(
                title = stringResource(R.string.direct),
                detail = stringResource(R.string.direct_detail),
                selected = selected == null,
                onSelect = { select(null) },
            )
            for (tunnel in tunnels) {
                Choice(
                    title = tunnel.name,
                    detail = detail(tunnel, store.outer(tunnel.name), tunnels),
                    selected = selected == tunnel.name,
                    onSelect = { select(tunnel.name) },
                    enabled = tunnel.info != null,
                    action = stringResource(if (tunnel.info != null) R.string.edit else R.string.delete),
                    onAction = { if (tunnel.info != null) edit(tunnel.name) else deleting = tunnel.name },
                )
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = { filePicker.launch(arrayOf("*/*")) }) {
                Text(stringResource(R.string.import_file))
            }
            OutlinedButton(onClick = {
                scanner.launch(
                    ScanOptions()
                        .setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                        .setPrompt(scanPrompt)
                        .setOrientationLocked(false)
                        .setBeepEnabled(false),
                )
            }) {
                Text(stringResource(R.string.scan_qr))
            }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    }

    draft?.let { current ->
        TunnelEditor(
            draft = current,
            outers = remember(current) { store.possibleOuters(current.original) },
            onSave = { name, config, outer, keepCopy -> save(current.original, name, config, outer, keepCopy) },
            onDelete = { deleting = current.original },
            onClose = { draft = null },
        )
    }

    deleting?.let { name ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.delete_question, name)) },
            text = {
                val used = remember(name) { name in RuleStore(context).tunnels() || store.carriesOthers(name) }
                Text(stringResource(R.string.delete_detail) + if (used) "\n\n" + stringResource(R.string.delete_used) else "")
            },
            confirmButton = {
                TextButton(onClick = {
                    select(if (selected == name) null else selected)
                    store.delete(name)
                    VpnState.tunnelChanged(context, name)
                    tunnels = store.list()
                    deleting = null
                    draft = null
                }) { Text(stringResource(R.string.delete)) }
            },
            dismissButton = {
                TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.cancel)) }
            },
        )
    }
}

@Composable
private fun detail(tunnel: Tunnel, outer: String?, tunnels: List<Tunnel>): String {
    val text = detail(tunnel)
    if (outer == null) return text
    val usable = tunnels.any { it.name == outer && it.info != null }
    return "$text\n" + stringResource(if (usable) R.string.tunnel_through else R.string.tunnel_outer_missing, outer)
}

@Composable
private fun detail(tunnel: Tunnel): String {
    val info = tunnel.info ?: return stringResource(R.string.tunnel_unreadable)
    if (info.tableOff) return stringResource(R.string.tunnel_table_off, info.endpoint)
    val scope = if (info.full) {
        stringResource(R.string.tunnel_full, info.endpoint)
    } else {
        stringResource(R.string.tunnel_split, info.endpoint, info.routes)
    }
    return if (info.hasDNS || !info.full) scope else "$scope\n${stringResource(R.string.tunnel_without_dns)}"
}

@Composable
internal fun Choice(
    title: String,
    detail: String,
    selected: Boolean,
    onSelect: () -> Unit,
    enabled: Boolean = true,
    action: String? = null,
    onAction: () -> Unit = {},
) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Row(
            modifier = Modifier
                .weight(1f)
                .selectable(selected, enabled = enabled, role = Role.RadioButton, onClick = onSelect)
                .padding(vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RadioButton(selected = selected, onClick = null, enabled = enabled)
            Column {
                Text(title, style = MaterialTheme.typography.titleMedium)
                Text(detail, style = MaterialTheme.typography.bodySmall)
            }
        }
        if (action != null) {
            TextButton(onClick = onAction) { Text(action) }
        }
    }
}

private fun Context.fileName(uri: Uri): String =
    contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)
        ?.use { if (it.moveToFirst()) it.getString(0) else null }
        .orEmpty()

/** Returns null if the file cannot be read or has more than [maxSize] bytes. */
internal fun Context.readText(uri: Uri, maxSize: Int): String? = runCatching {
    contentResolver.openInputStream(uri)?.use { input ->
        val buffer = ByteArray(maxSize + 1)
        var size = 0
        while (size < buffer.size) {
            val count = input.read(buffer, size, buffer.size - size)
            if (count < 0) break
            size += count
        }
        if (size > maxSize) null else String(buffer, 0, size)
    }
}.getOrNull()
