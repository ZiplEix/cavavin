package com.caveavin.app.data

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.security.MessageDigest
import java.util.concurrent.TimeUnit

data class AppRelease(
    val versionCode: Int,
    val versionName: String,
    val changelog: String,
    val sha256: String,
    val sizeBytes: Long,
    val apkUrl: String
)

class AppUpdater(
    context: Context,
    private val baseUrlProvider: () -> String
) {

    private val client: OkHttpClient = Tls12Compat.apply(
        context.applicationContext,
        OkHttpClient.Builder()
            .connectTimeout(10, TimeUnit.SECONDS)
            .readTimeout(60, TimeUnit.SECONDS)
    ).build()

    suspend fun fetchLatest(): AppRelease? = withContext(Dispatchers.IO) {
        val base = baseUrlProvider().trim().trimEnd('/')
        if (base.isEmpty()) return@withContext null

        val req = Request.Builder().url("$base/api/app/latest").get().build()
        client.newCall(req).execute().use { resp ->
            if (resp.code() == 404) return@withContext null
            val raw = resp.body()?.string().orEmpty()
            if (!resp.isSuccessful) {
                throw IOException("Erreur HTTP ${resp.code()}")
            }
            val obj = JSONObject(raw)
            AppRelease(
                versionCode = obj.optInt("version_code", 0),
                versionName = obj.optString("version_name", ""),
                changelog = obj.optString("changelog", ""),
                sha256 = obj.optString("sha256", ""),
                sizeBytes = obj.optLong("size_bytes", 0L),
                apkUrl = obj.optString("apk_url", "$base/api/app/latest.apk")
            )
        }
    }

    suspend fun downloadAndVerify(
        context: Context,
        release: AppRelease,
        onProgress: (Int) -> Unit
    ): File = withContext(Dispatchers.IO) {
        val baseDir = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            File(context.cacheDir, "updates")
        } else {
            File(context.externalCacheDir ?: context.cacheDir, "updates")
        }
        baseDir.mkdirs()

        val target = File(baseDir, "caveavin-update.apk")
        val tmp = File(baseDir, "caveavin-update.apk.part")

        val base = baseUrlProvider().trim().trimEnd('/')
        val downloadUrl = "$base/api/app/latest.apk"

        val req = Request.Builder().url(downloadUrl).get().build()
        client.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) throw IOException("Échec téléchargement (HTTP ${resp.code()})")
            val body = resp.body() ?: throw IOException("Réponse vide")
            val total = body.contentLength().takeIf { it > 0 } ?: release.sizeBytes
            val digest = MessageDigest.getInstance("SHA-256")

            body.byteStream().use { input ->
                FileOutputStream(tmp).use { output ->
                    val buffer = ByteArray(16 * 1024)
                    var readTotal = 0L
                    var lastPct = -1
                    while (true) {
                        val n = input.read(buffer)
                        if (n == -1) break
                        output.write(buffer, 0, n)
                        digest.update(buffer, 0, n)
                        readTotal += n
                        if (total > 0) {
                            val pct = ((readTotal * 100) / total).toInt().coerceIn(0, 100)
                            if (pct != lastPct) {
                                lastPct = pct
                                withContext(Dispatchers.Main) { onProgress(pct) }
                            }
                        }
                    }
                    output.flush()
                }
            }

            val actualHex = digest.digest().joinToString("") { "%02x".format(it) }
            if (release.sha256.isNotBlank() && !actualHex.equals(release.sha256, ignoreCase = true)) {
                tmp.delete()
                throw IOException("Empreinte SHA-256 invalide (téléchargement corrompu)")
            }
        }

        if (target.exists()) target.delete()
        if (!tmp.renameTo(target)) {
            throw IOException("Impossible de préparer le fichier APK")
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) {
            target.setReadable(true, false)
        }
        target
    }

    fun needsInstallPermission(context: Context): Boolean {
        return Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
            !context.packageManager.canRequestPackageInstalls()
    }

    fun openInstallPermissionSettings(context: Context) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val intent = Intent(
                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                Uri.parse("package:${context.packageName}")
            ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(intent)
        }
    }

    fun launchInstaller(context: Context, apkFile: File) {
        val intent = Intent(Intent.ACTION_VIEW).apply {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                val uri = FileProvider.getUriForFile(
                    context,
                    "${context.packageName}.fileprovider",
                    apkFile
                )
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            } else {
                setDataAndType(Uri.fromFile(apkFile), "application/vnd.android.package-archive")
            }
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }
}
