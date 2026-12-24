package dev.telaui;

import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.os.PersistableBundle;
import android.util.Log;

/** The system's clipboard, for Go (clipboard_android.go). */
final class Clip {
    // In the description of what this process wrote, to know it again.
    private static final String WRITTEN = "dev.telaui.written";
    private static long written = System.nanoTime();

    private Clip() {}

    private static ClipboardManager manager(Context c) {
        return c.getSystemService(ClipboardManager.class);
    }

    static void write(Context c) {
        ClipData clip = ClipData.newPlainText("", Shim.receive(Shim.copied()));
        PersistableBundle mark = new PersistableBundle();
        mark.putLong(WRITTEN, ++written);
        clip.getDescription().setExtras(mark);
        try {
            manager(c).setPrimaryClip(clip);
        } catch (RuntimeException e) { // a text over the limit of a transaction, about 1 MB
            Log.e("Tela", "the clipboard did not take the text", e);
        }
    }

    /** Answers Go; without read, only whether there is a text. */
    static void read(Context c, boolean read) {
        // null too while the app does not have the focus.
        ClipDescription d = manager(c).getPrimaryClipDescription();
        if (d == null) {
            Shim.clip(Shim.CLIP_NOTHING);
            return;
        }
        PersistableBundle mark = d.getExtras();
        if (mark != null && mark.getLong(WRITTEN) == written) {
            Shim.clip(Shim.CLIP_OWN);
            return;
        }
        if (!read) {
            Shim.clip(d.hasMimeType("text/*") ? Shim.CLIP_HAS_TEXT : Shim.CLIP_NOTHING);
            return;
        }
        ClipData clip = manager(c).getPrimaryClip();
        CharSequence text = clip != null && clip.getItemCount() > 0 ? clip.getItemAt(0).coerceToText(c) : "";
        Shim.send(text, 0, text.length());
        Shim.clip(text.length() > 0 ? Shim.CLIP_TEXT : Shim.CLIP_NOTHING);
    }
}
