package app.shuku.wear

import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import java.util.concurrent.ConcurrentLinkedQueue

/**
 * 一条单独的线程，专门做要等系统回话的事（播放器、手表自带语音）。蓝牙断开、系统的媒体服务或语音引擎出毛病时，
 * 这些调用可能一直不返回；以前在主线程上调，整个 App 就卡死：再点图标只看到启动画面，要重装、重启手表才好。
 * 现在最多卡住这一条线程，外面发现它 stuck 就丢掉、另开一条。
 */
class Lane(name: String) {
    private val thread = HandlerThread(name).apply { start() }
    val handler = Handler(thread.looper)
    private val waiting = ConcurrentLinkedQueue<Long>() // 还没做完的事是什么时候交代的

    fun post(task: () -> Unit) {
        waiting += SystemClock.uptimeMillis()
        val ok = handler.post {
            try { task() } catch (e: Exception) { Diag.log("${thread.name}：$e") } finally { waiting.poll() }
        }
        if (!ok) waiting.poll()
    }

    /** 最早交代的那件事过了 ms 还没做完 */
    fun stuck(ms: Long): Boolean = waiting.peek()?.let { SystemClock.uptimeMillis() - it > ms } ?: false

    /** 正卡在哪里（诊断记录用） */
    fun where(): String = Diag.stack(thread)

    /** 手上的事做完就结束 */
    fun quit() { thread.quitSafely() }
}
