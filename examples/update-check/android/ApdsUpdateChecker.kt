// ApdsUpdateChecker asks an APDS server whether a newer build of this app is
// published. Copy this file into an Android app; it needs only the platform and
// kotlinx-coroutines, and the INTERNET permission.
//
//     val checker = ApdsUpdateChecker("https://apps.example.com")
//     lifecycleScope.launch {
//         val update = runCatching { checker.check(this@MainActivity) }.getOrNull()
//         if (update != null) {
//             // Show update.bundleVersion and update.releaseNotes, then:
//             checker.openInstallPage(this@MainActivity, update)
//         }
//     }
//
// Installing the downloaded APK needs the "install unknown apps" permission for
// the browser, and password-protected projects never report updates.
package com.example.apds

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/** A newer build published on the server. */
data class ApdsUpdate(
    val uploadId: String,
    val bundleVersion: String,
    val buildNumber: String,
    val releaseNotes: String,
    val fileSize: Long,
    /** The build's install page. Open it in the browser to download the APK. */
    val installUrl: String,
    val readyAt: String,
)

class ApdsUpdateChecker(private val server: String) {
    /**
     * Returns the newer build, or null when this build is the latest or the
     * server has no published build for this app. Runs on Dispatchers.IO.
     */
    suspend fun check(context: Context): ApdsUpdate? = withContext(Dispatchers.IO) {
        val info = context.packageManager.getPackageInfo(context.packageName, 0)
        val versionCode = if (Build.VERSION.SDK_INT >= 28) {
            info.longVersionCode
        } else {
            @Suppress("DEPRECATION")
            info.versionCode.toLong()
        }
        val query = listOf(
            "platform" to "android",
            "bundle_id" to context.packageName,
            "bundle_version" to (info.versionName ?: ""),
            "build_number" to versionCode.toString(),
        ).joinToString("&") { (key, value) -> key + "=" + URLEncoder.encode(value, "UTF-8") }

        val connection = URL(server.trimEnd('/') + "/updates?" + query).openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 10_000
            connection.readTimeout = 10_000
            if (connection.responseCode != HttpURLConnection.HTTP_OK) {
                throw IOException("APDS answered HTTP ${connection.responseCode}")
            }
            val body = JSONObject(connection.inputStream.bufferedReader().use { it.readText() })
            val latest = body.optJSONObject("latest")
            if (!body.optBoolean("update_available") || latest == null) {
                null
            } else {
                ApdsUpdate(
                    uploadId = latest.optString("upload_id"),
                    bundleVersion = latest.optString("bundle_version"),
                    buildNumber = latest.optString("build_number"),
                    releaseNotes = latest.optString("release_notes"),
                    fileSize = latest.optLong("file_size"),
                    installUrl = latest.getString("install_url"),
                    readyAt = latest.optString("ready_at"),
                )
            }
        } finally {
            connection.disconnect()
        }
    }

    /** Opens the build's install page in the browser. */
    fun openInstallPage(context: Context, update: ApdsUpdate) {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(update.installUrl))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        context.startActivity(intent)
    }
}
