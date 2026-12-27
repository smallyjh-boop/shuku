package app.shuku.wear

import android.content.Context
import android.os.Bundle
import android.os.Handler
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import app.shuku.core.DeviceSpeech
import app.shuku.core.MixedText

/**
 * 手表自带语音。取声音列表、换声音、朗读都要跨进程等语音引擎，全在自己的线程（Lane）上做；
 * 引擎没反应就换一条线程、换一个引擎连接，不会卡住界面。这里的方法在主线程调用，结果也回到主线程。
 */
class WatchVoice(private val ctx: Context, private val main: Handler) {
    interface Listener {
        /** 开始读了；missing：手表没有这几种语言的声音，跳过了那几段 */
        fun onSpeaking(missing: List<String>)
        fun onDone()
        fun onError()

        /** 用不了（没有引擎、没反应、不会读这种文字） */
        fun onUnusable(why: String)
    }

    private var lane = Lane("shuku-voice")
    private var closed = false

    /** 每句（每次停下）加一：旧的结果作废 */
    @Volatile private var turn = 0
    private var last: String? = null // 这一句最后一段的编号（还没交代完是 null）
    private val ended = HashMap<String, Boolean>() // 已经读完的段 → 读成了没有（最后一段可能比“交代完了”先到）
    private var cur: Listener? = null

    // 下面两个跟着 lane 走，只在那条线程上用
    private class Engine(var tts: TextToSpeech? = null, @Volatile var state: Int = NEW, val waiting: ArrayList<() -> Unit> = ArrayList())
    private var engine = Engine()

    private val timeout = Runnable {
        val l = cur ?: return@Runnable
        Diag.log("手表语音 ${STUCK_MS / 1000} 秒没反应：${lane.where()}")
        turn++
        cur = null
        renew()
        l.onUnusable("手表自带语音没有反应")
    }

    private fun renew() {
        val e = engine
        lane.post { e.tts?.shutdown() }
        lane.quit()
        lane = Lane("shuku-voice")
        engine = Engine()
    }

    fun speak(text: String, speed: Float, l: Listener) {
        if (closed) return
        val my = ++turn
        cur = l
        last = null
        ended.clear()
        main.removeCallbacks(timeout)
        main.postDelayed(timeout, STUCK_MS)
        val e = engine
        val ln = lane
        ln.post { withEngine(e, ln) { say(e, my, text, speed, l) } }
    }

    // 引擎连好了就做，没连好先记着
    private fun withEngine(e: Engine, ln: Lane, task: () -> Unit) {
        when (e.state) {
            READY -> return task()
            FAILED -> {} // 上次没连上：重新连
            CONNECTING -> { e.waiting.clear(); e.waiting += task; return }
        }
        e.state = CONNECTING
        e.waiting.clear()
        e.waiting += task
        e.tts = TextToSpeech(ctx) { st ->
            ln.post {
                e.state = if (st == TextToSpeech.SUCCESS) READY else FAILED
                if (e.state == READY) e.tts?.setOnUtteranceProgressListener(progress)
                else { e.tts?.shutdown(); e.tts = null }
                val todo = e.waiting.toList()
                e.waiting.clear()
                todo.forEach { it() }
            }
        }
    }

    private fun say(e: Engine, my: Int, text: String, speed: Float, l: Listener) {
        if (my != turn) return
        val t = e.tts
        if (e.state != READY || t == null) return finish(my) { cur = null; l.onUnusable("手表上没有可用的语音引擎") }
        // 一句里混着几种文字：切成几段，每段换成那种语言的声音接着读；手表没有的语言跳过那一段
        t.setSpeechRate(speed)
        var lastId: String? = null
        val missing = LinkedHashSet<String>()
        for ((k, run) in MixedText.runs(text).withIndex()) {
            val ok = DeviceSpeech.use(t, run.locale)
            if (my != turn) return // 等声音的时候已经停了、换了一句
            if (!ok) { missing += MixedText.langName(run.locale); continue }
            val id = "$my#$k"
            t.speak(run.text, if (lastId == null) TextToSpeech.QUEUE_FLUSH else TextToSpeech.QUEUE_ADD, Bundle(), id)
            lastId = id
        }
        val end = lastId
        finish(my) {
            if (end == null) {
                cur = null
                l.onUnusable("手表自带语音不会读" + missing.joinToString("、").ifEmpty { "这种文字" })
                return@finish
            }
            last = end
            l.onSpeaking(missing.toList())
            ended[end]?.let { ok -> over(end, ok) }
        }
    }

    private fun finish(my: Int, task: () -> Unit) {
        main.post {
            if (my != turn || closed) return@post
            main.removeCallbacks(timeout)
            task()
        }
    }

    private val progress = object : UtteranceProgressListener() {
        override fun onStart(id: String?) {}
        override fun onDone(id: String?) { main.post { over(id, true) } }

        @Deprecated("Deprecated in Java")
        override fun onError(id: String?) { main.post { over(id, false) } }
    }

    private fun over(id: String?, ok: Boolean) {
        if (id == null || closed || id.substringBefore('#') != turn.toString()) return
        ended[id] = ok
        if (id != last) return
        last = null
        val l = cur ?: return
        cur = null
        if (ok) l.onDone() else l.onError()
    }

    fun stop() {
        turn++
        cur = null
        last = null
        main.removeCallbacks(timeout)
        val e = engine
        if (lane.stuck(STUCK_MS)) return renew()
        lane.post { e.waiting.clear(); e.tts?.stop() }
    }

    fun close() {
        if (closed) return
        closed = true
        turn++
        cur = null
        main.removeCallbacks(timeout)
        val e = engine
        lane.post { e.waiting.clear(); e.tts?.shutdown() }
        lane.quit()
    }

    private companion object {
        const val STUCK_MS = 20_000L // 引擎第一次启动、装声音要几秒
        const val NEW = 0
        const val CONNECTING = 1
        const val READY = 2
        const val FAILED = 3
    }
}
