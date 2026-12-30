package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import io.github.nixiesterling.drahtzieher.R

/** What the editor starts with. [original] is null if the tunnel is not stored yet. */
class Draft(val original: String?, val name: String, val config: String, val outer: String? = null)

/**
 * Edits the name and configuration of a tunnel on the whole screen.
 *
 * [outers] are the tunnels that can carry this one.
 * [onSave] stores the result and returns what is wrong with it, or null.
 */
@Composable
fun TunnelEditor(
    draft: Draft,
    outers: List<String>,
    onSave: (name: String, config: String, outer: String?, keepCopy: Boolean) -> String?,
    onDelete: () -> Unit,
    onClose: () -> Unit,
) {
    // Not saved with the state of the screen, because that would hand the private
    // key to Android in plain text.
    var name by remember { mutableStateOf(draft.name) }
    var config by remember { mutableStateOf(draft.config) }
    var outer by remember { mutableStateOf(draft.outer) }
    var keepCopy by remember { mutableStateOf(false) }
    var showKeys by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var discarding by remember { mutableStateOf(false) }

    fun close() {
        val changed = draft.original == null || name != draft.name || config != draft.config || outer != draft.outer
        if (changed) discarding = true else onClose()
    }

    Dialog(
        onDismissRequest = ::close,
        properties = DialogProperties(
            dismissOnClickOutside = false,
            usePlatformDefaultWidth = false,
            decorFitsSystemWindows = false,
            // Keeps private keys out of screenshots and the list of recent apps.
            securePolicy = SecureFlagPolicy.SecureOn,
        ),
    ) {
        Surface(Modifier.fillMaxSize()) {
            Column(
                Modifier.safeDrawingPadding().verticalScroll(rememberScrollState()).padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Text(
                    stringResource(if (draft.original == null) R.string.new_tunnel else R.string.edit_tunnel),
                    style = MaterialTheme.typography.headlineMedium,
                )
                OutlinedTextField(
                    value = name,
                    onValueChange = {
                        name = it
                        error = null
                    },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.tunnel_name)) },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = config,
                    onValueChange = {
                        config = it
                        error = null
                    },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.tunnel_config)) },
                    textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
                    visualTransformation = if (showKeys) VisualTransformation.None else HiddenKeys,
                    keyboardOptions = KeyboardOptions(
                        capitalization = KeyboardCapitalization.None,
                        autoCorrectEnabled = false,
                        keyboardType = KeyboardType.Ascii,
                    ),
                )
                Option(stringResource(R.string.show_keys), showKeys) { showKeys = it }
                if (outers.isNotEmpty() || draft.outer != null) {
                    OuterChoice(outers, outer) {
                        outer = it
                        error = null
                    }
                }
                if (draft.original != null) {
                    Option(stringResource(R.string.keep_copy), keepCopy) { keepCopy = it }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(enabled = name.isNotBlank(), onClick = { error = onSave(name, config, outer, keepCopy) }) {
                        Text(stringResource(R.string.save))
                    }
                    TextButton(onClick = ::close) { Text(stringResource(R.string.cancel)) }
                    if (draft.original != null) {
                        TextButton(onClick = onDelete) {
                            Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error)
                        }
                    }
                }
            }
        }
    }

    if (discarding) {
        AlertDialog(
            onDismissRequest = { discarding = false },
            title = { Text(stringResource(R.string.discard_question)) },
            confirmButton = {
                TextButton(onClick = onClose) { Text(stringResource(R.string.discard)) }
            },
            dismissButton = {
                TextButton(onClick = { discarding = false }) { Text(stringResource(R.string.keep_editing)) }
            },
        )
    }
}

/** Lets the user choose which tunnel carries this one. */
@Composable
private fun OuterChoice(outers: List<String>, selected: String?, onSelect: (String?) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(stringResource(R.string.connect_through), style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            // The current one may have been deleted. Hiding it would hide the problem.
            for (name in listOf(null) + (outers + listOfNotNull(selected)).distinct()) {
                FilterChip(
                    selected = name == selected,
                    onClick = { onSelect(name) },
                    label = { Text(name ?: stringResource(R.string.direct)) },
                )
            }
        }
        if (selected != null) {
            Text(stringResource(R.string.connect_through_hint, selected), style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun Option(text: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().toggleable(checked, role = Role.Checkbox, onValueChange = onChange).padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(checked = checked, onCheckedChange = null)
        Text(text)
    }
}

private object HiddenKeys : VisualTransformation {
    override fun filter(text: AnnotatedString) =
        TransformedText(AnnotatedString(hideKeys(text.text)), OffsetMapping.Identity)
}

private val secret = Regex("""^(\s*(?:PrivateKey|PresharedKey)\s*=[ \t]*)(.+)$""", setOf(RegexOption.IGNORE_CASE, RegexOption.MULTILINE))

/** Replaces secret keys with dots. The length stays the same, so the cursor fits. */
internal fun hideKeys(config: String): String =
    secret.replace(config) { it.groupValues[1] + "•".repeat(it.groupValues[2].length) }
