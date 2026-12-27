package app.shuku.wear

import android.app.Activity
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.widget.TextView
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.io.RandomAccessFile
import java.security.MessageDigest

/**
 * 手表 App 自己升级：新安装包跟着书库一起发布，手表从书库一段一段地下载（连不上书库时照样经手机转发），
 * 核对校验值后交给系统安装，不用手机上的 Wear OS 工具箱。
 * 用户允许过一次“安装应用”以后，Android 12 起系统可以不问就装上：充电、没在用的时候自动升级（UpgradeJob）。
 */
object Upgrade {
    class Release(val code: Int, val name: String, val size: Long, val sum: String)

    private const val FILE = "shuku-wear.apk"
    private const val PART = 256 * 1024

    /** 正在下载、安装（主页、后台任务不要同时来） */
    @Volatile private var busy = false

    /** 系统对安装的回话，回到主线程：要用户确认（question），或者没装成的原因。没人听的时候就算了，下次再来 */
    @Volatile var onAnswer: ((question: Intent?, problem: String) -> Unit)? = null

    /** 用户允许过安装应用，系统也够新：可以不问就装 */
    fun alone(ctx: Context) = Build.VERSION.SDK_INT >= 31 && ctx.packageManager.canRequestPackageInstalls()

    /** /api/clients 里的手表安装包；不比现在的新就返回 null */
    fun newer(w: JSONObject?): Release? {
        if (w == null || w.optInt("versionCode") <= BuildConfig.VERSION_CODE || w.optString("sha256").isEmpty() || w.optLong("size") <= 0) return null
        return Release(w.optInt("versionCode"), w.optString("versionName"), w.optLong("size"), w.optString("sha256"))
    }

    /** 问书库有没有新版本（在后台线程调用） */
    fun look(): Release? = newer(WearApp.app.json("/api/clients", 10000).optJSONObject("wear"))

    /** 下载并安装（在后台线程调用）。say：进度。装成了这个进程会被系统结束 */
    fun run(r: Release, stillOk: () -> Boolean = { true }, say: (String) -> Unit = {}) {
        synchronized(this) {
            if (busy) throw IOException("已经在升级了")
            busy = true
        }
        try {
            val f = fetch(r, say)
            if (!stillOk()) return
            say("正在安装，装好后再打开书库")
            install(WearApp.app, f)
        } finally {
            busy = false
        }
    }

    private fun fetch(r: Release, say: (String) -> Unit): File {
        val app = WearApp.app
        val dir = File(app.cacheDir, "upgrade").apply { mkdirs() }
        val f = File(dir, "${r.code}-${r.sum.take(12)}.apk")
        dir.listFiles()?.forEach { if (it != f) it.delete() } // 别的版本没下完的
        var said = -1
        RandomAccessFile(f, "rw").use { out ->
            var at = out.length()
            if (at > r.size) { out.setLength(0); at = 0 }
            while (at < r.size) {
                val pct = (at * 100 / r.size).toInt()
                if (pct != said) { said = pct; say("正在下载 $pct%") }
                val a = app.api("GET", "/api/clients/part/$FILE?from=$at&len=$PART", timeoutMs = 120_000)
                if (a.code == 404) throw IOException("书库还是旧版，等书库升级好再试")
                if (!a.ok) throw IOException(a.errorMessage())
                if (a.body.isEmpty()) break
                out.seek(at)
                out.write(a.body)
                at += a.body.size
            }
        }
        val md = MessageDigest.getInstance("SHA-256")
        f.inputStream().use { i ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = i.read(buf)
                if (n < 0) break
                md.update(buf, 0, n)
            }
        }
        if (!md.digest().joinToString("") { "%02x".format(it) }.equals(r.sum, ignoreCase = true)) {
            f.delete()
            throw IOException("下载的安装包不完整，请再试一次")
        }
        return f
    }

    private fun install(ctx: Context, f: File) {
        val pi = ctx.packageManager.packageInstaller
        pi.mySessions.forEach { runCatching { pi.abandonSession(it.sessionId) } }
        val id = pi.createSession(PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(ctx.packageName)
            setSize(f.length())
            if (Build.VERSION.SDK_INT >= 31) setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        })
        pi.openSession(id).use { s ->
            s.openWrite("app", 0, f.length()).use { o ->
                f.inputStream().use { it.copyTo(o) }
                s.fsync(o)
            }
            // 系统要把结果写进这个 Intent，所以必须是可改的
            val mutable = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
            s.commit(PendingIntent.getBroadcast(ctx, id, Intent(ctx, UpgradeAnswer::class.java), PendingIntent.FLAG_UPDATE_CURRENT or mutable).intentSender)
        }
    }

    /** 装成了以后，下载的安装包没用了 */
    fun clean(ctx: Context) {
        File(ctx.cacheDir, "upgrade").listFiles()?.forEach {
            if ((it.name.substringBefore('-').toIntOrNull() ?: 0) <= BuildConfig.VERSION_CODE) it.delete()
        }
    }
}

/** 系统安装器的回话 */
class UpgradeAnswer : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        val st = i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        if (st == PackageInstaller.STATUS_SUCCESS) return
        if (st == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            @Suppress("DEPRECATION")
            Upgrade.onAnswer?.invoke(i.getParcelableExtra(Intent.EXTRA_INTENT), "")
            return
        }
        val why = when (st) {
            PackageInstaller.STATUS_FAILURE_ABORTED -> "没有安装，点一下再试"
            PackageInstaller.STATUS_FAILURE_STORAGE -> "手表空间不够了"
            PackageInstaller.STATUS_FAILURE_CONFLICT, PackageInstaller.STATUS_FAILURE_INVALID -> "签名不一样，要卸载后重装"
            PackageInstaller.STATUS_FAILURE_BLOCKED -> "手表的系统不让安装"
            else -> "没装成"
        }
        Diag.log("升级没装成：$why（$st ${i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty().take(200)}）")
        Upgrade.onAnswer?.invoke(null, why)
    }
}

/** 充电的时候看看有没有新版本；允许过安装、没在用、没在听书，就自己装上 */
class UpgradeJob : JobService() {
    override fun onStartJob(p: JobParameters): Boolean {
        val app = WearApp.app
        if (!app.config.configured || !Upgrade.alone(this)) return false
        Thread({
            try {
                val r = if (idle(app)) Upgrade.look() else null
                if (r != null) Upgrade.run(r, { idle(app) })
            } catch (e: Exception) {
                Diag.log("自动升级没成：${e.message ?: e.javaClass.simpleName}")
            }
            jobFinished(p, false)
        }, "shuku-upgrade").start()
        return true
    }

    override fun onStopJob(p: JobParameters) = false // 下次充电再来，下了一半的接着下

    private fun idle(app: WearApp) = !app.shown && ListenService.now == null

    companion object {
        private const val ID = 1

        fun plan(ctx: Context) {
            val js = ctx.getSystemService(JobScheduler::class.java) ?: return
            if (js.getPendingJob(ID) != null) return
            js.schedule(JobInfo.Builder(ID, ComponentName(ctx, UpgradeJob::class.java))
                .setPeriodic(6 * 3600_000L)
                .setRequiresCharging(true)
                .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                .setPersisted(true)
                .build())
        }
    }
}

/** 升级页：现在的版本、新版本，点一下升级；第一次请用户允许书库安装应用 */
class UpgradeActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var button: TextView
    private lateinit var auto: TextView
    private var release: Upgrade.Release? = null
    private var working = false
    private var askedToAllow = false
    private var waitingAllow = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val (_, col) = Ui.page(this)
        col.addView(Ui.text(this, "手表 App 升级", 16f, bold = true, center = true))
        col.addView(Ui.text(this, "现在是 ${BuildConfig.VERSION_NAME}", 11f, Ui.INK2, center = true), Ui.lp(this, 4f))
        status = Ui.text(this, "", 13f, center = true).also { col.addView(it, Ui.lp(this, 10f)) }
        button = Ui.button(this, "检查", primary = true) { if (release == null) look() else go() }.also { col.addView(it, Ui.lp(this, 10f)) }
        auto = Ui.text(this, "", 11f, Ui.INK2, center = true).also { col.addView(it, Ui.lp(this, 10f)) }
        auto.setOnClickListener { if (!Upgrade.alone(this)) openAllow() }
        look()
    }

    override fun onResume() {
        super.onResume()
        auto.text = when {
            Upgrade.alone(this) -> "以后充电、没在用的时候会自动升级"
            Build.VERSION.SDK_INT >= 31 -> "点这里允许书库安装应用，以后充电时自动升级"
            else -> ""
        }
        // 刚从“允许安装”那一页回来、已经允许了：接着升级，不用再点一次
        if (waitingAllow) {
            waitingAllow = false
            if (packageManager.canRequestPackageInstalls()) go() else status.text = "还没有允许。点“升级”照样可以试，手表会再问"
        }
    }

    override fun onDestroy() {
        Upgrade.onAnswer = null
        super.onDestroy()
    }

    private fun say(s: String) = runOnUiThread { if (!isDestroyed) status.text = s }

    private fun done(s: String) = runOnUiThread {
        if (isDestroyed) return@runOnUiThread
        working = false
        status.text = s
        button.text = if (release == null) "再检查一次" else "升级"
    }

    private fun look() {
        if (working) return
        working = true
        status.text = "正在看有没有新版本…"
        WearApp.app.io.execute {
            try {
                val r = Upgrade.look()
                release = r
                done(if (r == null) "已经是最新版" else "有新版本 ${r.name}（${maxOf(1, r.size / (1 shl 20))}MB）")
            } catch (e: Exception) {
                done(e.message ?: WearApp.OFFLINE)
            }
        }
    }

    private fun openAllow(): Boolean = runCatching {
        startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:$packageName")))
    }.isSuccess

    private fun go() {
        val r = release ?: return
        if (working) return
        // 先请用户允许一次；手表没有这一页、或者没允许也接着装，系统安装时会自己问
        if (!packageManager.canRequestPackageInstalls() && !askedToAllow) {
            askedToAllow = true
            if (openAllow()) {
                status.text = "请打开“允许”，再返回"
                waitingAllow = true
                return
            }
        }
        working = true
        Upgrade.onAnswer = { q, why ->
            if (q != null) done(if (runCatching { startActivity(q) }.isSuccess) "请在弹出的窗口点“安装”" else "手表没有弹出安装窗口，请照旧在手机上点“更新手表”")
            else done(why)
        }
        button.text = "升级中"
        Thread({
            try {
                Upgrade.run(r, say = { say(it) })
            } catch (e: Exception) {
                done("没升级成：${e.message ?: e.javaClass.simpleName}")
            }
        }, "shuku-upgrade").start()
    }
}
