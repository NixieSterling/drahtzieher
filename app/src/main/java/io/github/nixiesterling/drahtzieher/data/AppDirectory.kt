package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import android.graphics.Bitmap
import androidx.core.graphics.drawable.toBitmap
import java.util.concurrent.ConcurrentHashMap

/** Name and icon of an app. [name] is null if Android does not know it. */
class AppInfo(val name: String?, val icon: Bitmap?)

/** Finds the app behind a UID and remembers it, because asking Android is slow. */
class AppDirectory(context: Context) {
    private val packages = context.packageManager
    private val iconSize = (ICON_DP * context.resources.displayMetrics.density).toInt()
    private val known = ConcurrentHashMap<Int, AppInfo>()

    fun find(uid: Int): AppInfo = known.getOrPut(uid) { load(uid) }

    private fun load(uid: Int): AppInfo {
        if (uid < 0) return AppInfo(null, null)
        // System components often share one UID. None of their names would be right.
        val candidates = packages.getPackagesForUid(uid).orEmpty()
        val app = candidates.singleOrNull()?.let {
            runCatching { packages.getApplicationInfo(it, 0) }.getOrNull()
        }
        if (app == null) {
            val name = when (uid) {
                ROOT_UID -> "Android (root)"
                SYSTEM_UID -> "Android"
                DNS_UID -> "Android DNS"
                else -> packages.getNameForUid(uid)?.substringBefore(':') ?: "UID $uid"
            }
            return AppInfo(name, null)
        }
        val icon = runCatching { app.loadIcon(packages).toBitmap(iconSize, iconSize) }.getOrNull()
        return AppInfo(app.loadLabel(packages).toString(), icon)
    }

    private companion object {
        const val ICON_DP = 40
        const val ROOT_UID = 0
        const val SYSTEM_UID = 1000
        const val DNS_UID = 1051
    }
}
