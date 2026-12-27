package dev.telaui;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import java.util.ArrayList;
import java.util.List;

/**
 * The system's share sheet. It tells the app the user chose with a broadcast,
 * and that it closed as the result of an activity, which says nothing else.
 */
final class Share {
    static final int CANCELED = 0, CHOSEN = 1, FAILED = 2;
    static final int CODE = 1; // of its result

    // The sheet that is open, or 0. Of the process: an activity may end meanwhile.
    private static int open;

    private Share() {}

    static void open(Activity a, int id, String title, String text, List<String> paths) {
        Intent i = new Intent(paths.size() > 1 ? Intent.ACTION_SEND_MULTIPLE : Intent.ACTION_SEND);
        i.setType("text/plain");
        if (!title.isEmpty()) {
            i.putExtra(Intent.EXTRA_SUBJECT, title).putExtra(Intent.EXTRA_TITLE, title);
        }
        if (!text.isEmpty()) {
            i.putExtra(Intent.EXTRA_TEXT, text);
        }
        if (!paths.isEmpty()) {
            files(a, i, paths);
        }
        // The id makes it another one than the last, and keeps it from being told twice.
        PendingIntent chosen = PendingIntent.getBroadcast(a, id, new Intent(a, Chosen.class).putExtra("id", id),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        open = id;
        try {
            a.startActivityForResult(Intent.createChooser(i, null, chosen.getIntentSender()), CODE);
        } catch (RuntimeException e) { // a text over the limit of a transaction, about 1 MB
            String why = e.toString();
            Shim.send(why, 0, why.length());
            end(id, FAILED);
        }
    }

    private static void files(Activity a, Intent i, List<String> paths) {
        ArrayList<Uri> uris = new ArrayList<>();
        String type = null;
        ClipData clip = null; // the permission to read goes with it
        for (String path : paths) {
            Uri uri = Files.uri(a, path);
            uris.add(uri);
            type = type == null ? Files.type(path) : common(type, Files.type(path));
            if (clip == null) {
                clip = ClipData.newRawUri("", uri);
            } else {
                clip.addItem(new ClipData.Item(uri));
            }
        }
        i.setType(type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION).setClipData(clip);
        if (uris.size() == 1) {
            i.putExtra(Intent.EXTRA_STREAM, uris.get(0));
        } else {
            i.putParcelableArrayListExtra(Intent.EXTRA_STREAM, uris);
        }
    }

    private static String common(String a, String b) {
        String kind = a.substring(0, a.indexOf('/') + 1);
        return a.equals(b) ? a : b.startsWith(kind) ? kind + "*" : "*/*";
    }

    /** The sheet closed. What the user chose in it may be told after. */
    static void closed() {
        int id = open;
        if (id != 0) {
            new Handler(Looper.getMainLooper()).postDelayed(() -> end(id, CANCELED), 500);
        }
    }

    private static void end(int id, int how) {
        if (id != 0 && id == open) {
            open = 0;
            Shim.shared(id, how);
        }
    }

    /** Hears of the app that the user chose. In a new process, which has no Go, no sheet is open. */
    public static final class Chosen extends BroadcastReceiver {
        @Override
        public void onReceive(Context c, Intent i) {
            end(i.getIntExtra("id", 0), CHOSEN);
        }
    }
}
