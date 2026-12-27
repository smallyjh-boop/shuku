package app.shuku.wear

import android.app.Activity
import android.content.Context
import android.os.Bundle

/** 诊断记录：卡死、闪退的时候卡在哪里。可以发到手机，在手机的“诊断记录”里看、拍下来 */
class DiagActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val (_, col) = Ui.page(this)
        col.addView(Ui.text(this, "诊断记录", 16f, bold = true, center = true))
        col.addView(Ui.text(this, Diag.about(), 10f, Ui.INK2, center = true), Ui.lp(this, 4f))
        val status = Ui.text(this, "", 11f, Ui.INK2, center = true)
        col.addView(Ui.button(this, "发到手机", primary = true) {
            status.text = "正在发…"
            WearApp.app.io.execute {
                val ok = toPhone(WearApp.app)
                runOnUiThread { if (!isDestroyed) status.text = if (ok) "已发到手机：手机书库 App 的“设置 → 手机 App → 诊断记录”" else "没连上手机" }
            }
        }, Ui.lp(this, 8f))
        col.addView(status, Ui.lp(this, 4f))
        // 新的在上面
        val lines = Diag.read().lines().filter { it.isNotBlank() }.asReversed()
        if (lines.isEmpty()) col.addView(Ui.text(this, "没有卡死、闪退的记录", 12f, Ui.INK2, center = true), Ui.lp(this, 8f))
        for (l in lines.take(30)) col.addView(Ui.text(this, l.take(700), 10f, Ui.INK2), Ui.lp(this, 8f))
    }

    companion object {
        /** 在后台线程调用。返回有没有发到 */
        fun toPhone(ctx: Context): Boolean {
            val text = (listOf(Diag.about()) + Diag.read().lines().filter { it.isNotBlank() }.takeLast(10).map { it.take(1500) }).joinToString("\n")
            return PhoneLink.send(ctx, "/shuku/diag", text.toByteArray())
        }
    }
}
