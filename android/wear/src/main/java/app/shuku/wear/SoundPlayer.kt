package app.shuku.wear

import android.content.Context
import android.media.AudioAttributes
import android.media.MediaPlayer
import android.os.Handler
import android.os.PowerManager
import java.io.File

/**
 * 放一句一句的语音文件。MediaPlayer 的 prepare、stop、release 都要等系统的媒体服务，全在自己的线程（Lane）上做；
 * 这里的方法在主线程调用，马上返回，结果也回到主线程。
 */
class SoundPlayer(private val ctx: Context, private val main: Handler) {
    /** onReady：开始放了（或者按着暂停准备好了），参数是时长（毫秒）；onFail：stuck 表示系统的播放器没反应（文件没坏） */
    inner class Track(
        val file: File, private var rate: Float, private val onReady: (Int) -> Unit,
        private val onEnd: () -> Unit, private val onFail: (e: Exception, stuck: Boolean) -> Unit,
    ) {
        private val my = lane
        @Volatile private var dead = false
        @Volatile private var want = true // 要不要出声
        private var mp: MediaPlayer? = null // 只在 my 线程上用
        private var ready = false // 只在主线程上用

        private val timeout = Runnable {
            if (dead || ready) return@Runnable
            dead = true
            Diag.log("播放器 ${STUCK_MS / 1000} 秒没反应：${my.where()}")
            renew(my)
            onFail(IllegalStateException("手表的播放器没有反应"), true)
        }

        internal fun open() {
            main.postDelayed(timeout, STUCK_MS)
            my.post {
                if (dead) return@post
                val p = MediaPlayer()
                mp = p
                try {
                    p.setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
                    p.setWakeMode(ctx, PowerManager.PARTIAL_WAKE_LOCK)
                    p.setDataSource(file.path)
                    p.setOnCompletionListener { back { onEnd() } }
                    p.setOnErrorListener { _, what, extra ->
                        back { dead = true; my.post { drop() }; onFail(IllegalStateException("播放出错 $what/$extra"), false) }
                        true
                    }
                    p.prepare()
                    val ms = p.duration
                    if (want && !dead) go(p)
                    back { arrived(); onReady(ms) }
                } catch (e: Exception) {
                    drop()
                    back { dead = true; main.removeCallbacks(timeout); onFail(e, false) }
                }
            }
        }

        /** 系统的播放器回话了 */
        private fun arrived() {
            ready = true
            main.removeCallbacks(timeout)
        }

        private fun back(task: () -> Unit) { main.post { if (!dead) task() } }

        private fun go(p: MediaPlayer) {
            speed(p)
            p.start()
        }

        private fun speed(p: MediaPlayer) {
            try { if (kotlin.math.abs(p.playbackParams.speed - rate) > 0.01f) p.playbackParams = p.playbackParams.setSpeed(rate) } catch (e: Exception) {}
        }

        private fun drop() {
            val p = mp ?: return
            mp = null
            try { p.stop() } catch (e: Exception) {}
            p.release()
        }

        /** 前面交代的事（暂停等）还卡着：别再用它，重新放这一句 */
        fun stuck() = my.stuck(3000)

        fun pause() {
            want = false
            my.post { if (!want) try { mp?.takeIf { it.isPlaying }?.pause() } catch (e: Exception) {} }
        }

        fun resume() {
            want = true
            if (ready) { // 还没准备好的话，open 那边已经在计时了
                ready = false
                main.removeCallbacks(timeout)
                main.postDelayed(timeout, STUCK_MS)
            }
            my.post {
                if (want && !dead) try {
                    mp?.let { go(it) }
                    back { arrived() }
                } catch (e: Exception) {
                    back { dead = true; main.removeCallbacks(timeout); my.post { drop() }; onFail(e, false) }
                } else back { arrived() }
            }
        }

        /** 换语速（正在放的时候） */
        fun setRate(v: Float) {
            my.post {
                rate = v
                mp?.let { p -> if (p.isPlaying) speed(p) }
            }
        }

        fun release() {
            if (dead) return
            dead = true
            main.removeCallbacks(timeout)
            my.post { drop() }
        }
    }

    private var lane = Lane("shuku-player")

    private fun renew(old: Lane) {
        if (lane !== old) return
        old.quit()
        lane = Lane("shuku-player")
    }

    fun play(file: File, rate: Float, onReady: (Int) -> Unit, onEnd: () -> Unit, onFail: (Exception, Boolean) -> Unit): Track {
        // 上一句还卡在系统里（比如 release 一直不回来）：不等它，另开一条线程
        if (lane.stuck(3000)) {
            Diag.log("播放器卡住，换一个：${lane.where()}")
            renew(lane)
        }
        return Track(file, rate, onReady, onEnd, onFail).also { it.open() }
    }

    fun quit() = lane.quit()

    private companion object { const val STUCK_MS = 12_000L }
}
