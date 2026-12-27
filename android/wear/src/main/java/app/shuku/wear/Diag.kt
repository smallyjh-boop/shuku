package app.shuku.wear

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context
import android.os.Build
import android.os.Debug
import android.os.Handler
import android.os.Looper
import android.os.Process
import android.os.SystemClock
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * 诊断记录和“卡死自救”。手表上出过几次：点图标只看到启动画面，一直进不去，要重装或者重启手表才好——
 * 主线程卡住了，而进程还活着，再点多少次都是进到这个卡住的进程里。
 *   1. 后台线程每 10 秒看一次主线程有没有反应，没反应就把它卡在哪里记下来；一直没反应（约 30 秒）就结束这个进程，
 *      再点图标就是全新的，不用重启手表。
 *   2. 系统自己记的“没有响应”（带调用栈）、闪退也抄进来，包括装这一版以前的。
 * 首页“更多 → 诊断记录”能看，能发到手机（手机的“诊断记录”里看）。
 */
object Diag {
    private const val MAX_LINES = 80
    private const val TICK = 10_000L
    private const val LIMIT = 3 // 连着几次没反应就结束进程
    private const val LIMIT_START = 5 // 进程刚起来的一分钟多给一点时间（手表刚开机时很慢）
    private val lock = Any()
    private lateinit var file: File

    /** 启动时最先调用，只做很快的事 */
    fun init(ctx: Context) {
        file = File(ctx.filesDir, "diag.log")
        Thread({ watch() }, "shuku-watchdog").apply { isDaemon = true }.start()
    }

    fun log(msg: String) {
        if (!::file.isInitialized) return
        synchronized(lock) {
            try {
                file.appendText(SimpleDateFormat("MM-dd HH:mm:ss", Locale.US).format(Date()) + "  " + msg.replace('\n', ' ') + "\n")
                if (file.length() > 32 * 1024) file.writeText(file.readLines().takeLast(MAX_LINES / 2).joinToString("\n", postfix = "\n"))
            } catch (e: Exception) {}
        }
    }

    fun read(): String = synchronized(lock) {
        try { if (::file.isInitialized && file.exists()) file.readLines().takeLast(MAX_LINES).joinToString("\n") else "" } catch (e: Exception) { "" }
    }

    fun stack(t: Thread): String = t.stackTrace.take(16).joinToString(" < ") { "${it.className.substringAfterLast('.')}.${it.methodName}:${it.lineNumber}" }

    private fun watch() {
        val main = Handler(Looper.getMainLooper())
        val born = SystemClock.uptimeMillis()
        while (true) {
            val seen = booleanArrayOf(false)
            main.post { synchronized(seen) { seen[0] = true } }
            var missed = 0
            while (true) {
                val t0 = SystemClock.elapsedRealtime()
                try { Thread.sleep(TICK) } catch (e: InterruptedException) { return }
                if (synchronized(seen) { seen[0] }) break
                // 手表睡着了、系统把这个进程冻住了：这一段不算（主线程也没机会跑）
                if (SystemClock.elapsedRealtime() - t0 > TICK + 3000 || Debug.isDebuggerConnected()) continue
                missed++
                if (missed == 1) log("界面卡住了：" + stack(Looper.getMainLooper().thread))
                val limit = if (SystemClock.uptimeMillis() - born < 70_000) LIMIT_START else LIMIT
                if (missed >= limit) {
                    log("一直没反应，结束重来：" + stack(Looper.getMainLooper().thread))
                    Process.killProcess(Process.myPid())
                    return
                }
            }
            if (missed > 0) log("界面恢复了，卡了约 ${missed * TICK / 1000} 秒")
        }
    }

    /**
     * 上次以后，系统记下的没响应、闪退（在后台线程调用）。有新的卡死记录就返回 true。
     */
    fun collect(ctx: Context): Boolean {
        val prefs = ctx.getSharedPreferences("diag", Context.MODE_PRIVATE)
        val since = prefs.getLong("exit_at", 0)
        val all = try {
            ctx.getSystemService(ActivityManager::class.java)?.getHistoricalProcessExitReasons(null, 0, 12).orEmpty()
        } catch (e: Exception) {
            emptyList<ApplicationExitInfo>()
        }
        val fresh = all.filter { it.timestamp > since }.sortedBy { it.timestamp }
        var hang = false
        for (x in fresh) {
            val at = SimpleDateFormat("MM-dd HH:mm", Locale.US).format(Date(x.timestamp))
            when (x.reason) {
                ApplicationExitInfo.REASON_ANR -> {
                    hang = true
                    log("[$at] 系统记录：没有响应。${x.description.orEmpty().take(200)} 卡在：${anrStack(x)}")
                }
                ApplicationExitInfo.REASON_CRASH, ApplicationExitInfo.REASON_CRASH_NATIVE, ApplicationExitInfo.REASON_INITIALIZATION_FAILURE -> {
                    hang = true
                    log("[$at] 系统记录：闪退。${x.description.orEmpty().take(300)}")
                }
                ApplicationExitInfo.REASON_LOW_MEMORY -> log("[$at] 系统记录：手表内存不够，关掉了 App")
            }
        }
        fresh.lastOrNull()?.let { prefs.edit().putLong("exit_at", it.timestamp).apply() }
        val killed = read().lines().lastOrNull { it.contains("结束重来") }
        if (killed != null && killed != prefs.getString("killed", "")) {
            prefs.edit().putString("killed", killed).apply()
            hang = true
        }
        return hang
    }

    /** 系统存的没响应现场里，主线程的调用栈 */
    private fun anrStack(x: ApplicationExitInfo): String = try {
        x.traceInputStream?.bufferedReader()?.useLines { lines -> mainStack(lines) } ?: "（系统没存现场）"
    } catch (e: Exception) {
        "（读不出来：${e.message}）"
    }

    internal fun mainStack(lines: Sequence<String>): String {
        val out = ArrayList<String>()
        var on = false
        for (l in lines) {
            if (!on) {
                if (l.startsWith("\"main\"")) on = true
                continue
            }
            if (l.isBlank()) break
            val s = l.trim()
            when {
                s.startsWith("at ") || s.startsWith("- ") -> out += s.removePrefix("at ")
                // 系统库的几层只留函数名，免得把后面 App 自己的几层挤掉
                s.startsWith("native:") && out.size < 8 -> out += s.substringAfter(" (", "").substringBefore('+').take(60)
            }
            if (out.size >= 26) break
        }
        return out.joinToString(" < ").ifEmpty { "（没有主线程的记录）" }
    }

    fun about(): String = "${Build.MANUFACTURER} ${Build.MODEL} · 安卓 ${Build.VERSION.RELEASE} · 书库 ${BuildConfig.VERSION_NAME}"
}
