package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.nixiesterling.drahtzieher.R

/** A button that shows the licenses of this app and the libraries in it. */
@Composable
internal fun Licenses() {
    var open by rememberSaveable { mutableStateOf(false) }
    TextButton(onClick = { open = true }) { Text(stringResource(R.string.licenses)) }
    if (!open) return
    val assets = LocalContext.current.assets
    val paragraphs = remember {
        assets.open("licenses.txt").bufferedReader().use { it.readText() }.split(Regex("\n\\s*\n"))
    }
    Dialog({ open = false }, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.safeDrawingPadding().padding(24.dp)) {
                Text(stringResource(R.string.licenses), style = MaterialTheme.typography.headlineMedium)
                LazyColumn(Modifier.weight(1f)) {
                    items(paragraphs) {
                        Text(it, Modifier.padding(vertical = 6.dp), style = MaterialTheme.typography.bodySmall)
                    }
                }
                TextButton(onClick = { open = false }) { Text(stringResource(R.string.close)) }
            }
        }
    }
}
