package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import java.io.File
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

/** Which packets a capture records. */
enum class IpFilter(val version: Int, val suffix: String) {
    ALL(0, ""),
    V4(4, "-ipv4"),
    V6(6, "-ipv6"),
}

/** Recorded pcap files. Only this app can read them, and they are not backed up. */
class CaptureStore(context: Context) {
    private val directory = File(context.noBackupFilesDir, "captures").apply { mkdirs() }

    /** The newest capture comes first. */
    fun list(): List<File> = directory.listFiles().orEmpty().sortedByDescending { it.name }

    fun newFile(filter: IpFilter): File {
        val time = LocalDateTime.now().format(DateTimeFormatter.ofPattern("yyyy-MM-dd_HH-mm-ss"))
        return File(directory, "$time${filter.suffix}.pcap")
    }
}
