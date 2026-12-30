package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.tunnelOf

/** Rules by network and by app. */
@Composable
fun RoutingScreen(modifier: Modifier = Modifier) {
    var page by rememberSaveable { mutableIntStateOf(0) }
    val pages = listOf(R.string.routing_networks, R.string.routing_apps)
    Column(modifier) {
        Text(
            stringResource(R.string.routing_title),
            Modifier.padding(start = 24.dp, end = 24.dp, top = 24.dp, bottom = 16.dp),
            style = MaterialTheme.typography.headlineMedium,
        )
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 24.dp)) {
            pages.forEachIndexed { index, title ->
                SegmentedButton(
                    selected = page == index,
                    onClick = { page = index },
                    shape = SegmentedButtonDefaults.itemShape(index, pages.size),
                ) { Text(stringResource(title)) }
            }
        }
        if (page == 0) RoutesPage() else AppsPage()
    }
}

/** The name of an action or a tunnel, as routes and app rules store it. */
@Composable
internal fun targetName(target: String): String = tunnelOf(target) ?: stringResource(
    when (target) {
        Mobile.ActionTunnel -> R.string.action_tunnel
        Mobile.ActionDirect -> R.string.action_direct
        Mobile.ActionBlock -> R.string.action_block
        else -> R.string.action_default
    },
)
