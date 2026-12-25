package dev.telaui;

import android.app.Activity;
import android.content.ClipData;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.provider.OpenableColumns;
import android.util.Log;
import android.webkit.MimeTypeMap;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * The system's document picker (dialogs_android.go). What the user opens is
 * copied to the folder that Go gives, as 0, 1, 2..., and Go names it. What the
 * user makes gets what Go has written, each time that it says so.
 */
final class Documents {
    static final int CANCELED = 0, CHOSEN = 1, FAILED = 2;

    // The result's code has the id of the dialog, after Share's.
    private static final int CODE = 1000;

    // Of the process, as the program is: an activity may be made again meanwhile.
    private static int open; // the dialog on the screen, or 0
    private static String folder; // for its documents, or null when it makes one
    private static final Map<Integer, Uri> made = new HashMap<>();

    // A document may come from a server. One write after another, in order.
    private static final ExecutorService writer = Executors.newSingleThreadExecutor();

    private Documents() {}

    static void pick(Activity a, int id, String to, boolean several, List<String> extensions) {
        Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT);
        String[] types = types(extensions);
        i.setType(types.length == 1 ? types[0] : "*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, several);
        if (types.length > 1) {
            i.putExtra(Intent.EXTRA_MIME_TYPES, types);
        }
        show(a, id, to, i);
    }

    static void create(Activity a, int id, String name) {
        show(a, id, null, new Intent(Intent.ACTION_CREATE_DOCUMENT)
                .setType(dev.telaui.Files.type(name)).putExtra(Intent.EXTRA_TITLE, name));
    }

    /** The types of the extensions, or none when the system does not know one: it would hide its files. */
    private static String[] types(List<String> extensions) {
        ArrayList<String> types = new ArrayList<>();
        for (String e : extensions) {
            String type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(e.substring(1).toLowerCase(Locale.ROOT));
            if (type == null) {
                return new String[0];
            }
            if (!types.contains(type)) {
                types.add(type);
            }
        }
        return types.toArray(new String[0]);
    }

    private static void show(Activity a, int id, String to, Intent i) {
        open = id;
        folder = to;
        try {
            a.startActivityForResult(i.addCategory(Intent.CATEGORY_OPENABLE), CODE + id);
        } catch (RuntimeException e) { // a device without the picker
            open = 0;
            end(id, FAILED, e.toString());
        }
    }

    /** The picker closed, over this activity or the one before. */
    static void closed(Context activity, int code, int result, Intent data) {
        int id = code - CODE;
        if (id != open || id == 0) {
            return; // of a process that ended, or replaced
        }
        open = 0;
        List<Uri> uris = new ArrayList<>();
        if (result == Activity.RESULT_OK && data != null) {
            ClipData several = data.getClipData();
            for (int i = 0; several != null && i < several.getItemCount(); i++) {
                uris.add(several.getItemAt(i).getUri());
            }
            if (uris.isEmpty() && data.getData() != null) {
                uris.add(data.getData());
            }
        }
        if (uris.isEmpty()) {
            end(id, CANCELED, "");
            return;
        }
        String to = folder;
        if (to == null) {
            made.put(id, uris.get(0));
        }
        ContentResolver r = activity.getApplicationContext().getContentResolver();
        new Thread(() -> read(r, id, uris, to)).start();
    }

    /** The activity ends, and nobody would tell. */
    static void gone() {
        int id = open;
        open = 0;
        if (id != 0) {
            end(id, CANCELED, "");
        }
    }

    private static void read(ContentResolver r, int id, List<Uri> uris, String to) {
        ArrayList<String> names = new ArrayList<>();
        int how = CHOSEN;
        String text;
        try {
            for (Uri u : uris) {
                if (to != null) {
                    try (InputStream in = r.openInputStream(u)) {
                        if (in == null) {
                            throw new FileNotFoundException(u.toString());
                        }
                        Files.copy(in, new File(to, String.valueOf(names.size())).toPath());
                    }
                }
                names.add(name(r, u));
            }
            text = String.join("\0", names);
        } catch (IOException | RuntimeException e) {
            how = FAILED;
            text = e.toString();
        }
        int h = how;
        String t = text;
        new Handler(Looper.getMainLooper()).post(() -> end(id, h, t));
    }

    private static String name(ContentResolver r, Uri u) {
        try (Cursor c = r.query(u, new String[] {OpenableColumns.DISPLAY_NAME}, null, null, null)) {
            if (c != null && c.moveToFirst() && c.getString(0) != null) {
                return c.getString(0).replace('\0', '_');
            }
        }
        String last = u.getLastPathSegment();
        return last == null ? "" : last;
    }

    private static void end(int id, int how, String text) {
        Shim.send(text, 0, text.length());
        Shim.picked(id, how);
    }

    /** Gives the document that dialog id made what the file has. */
    static void write(Context activity, int id, String path) {
        Uri u = made.get(id);
        ContentResolver r = activity.getApplicationContext().getContentResolver();
        writer.execute(() -> {
            try (OutputStream out = r.openOutputStream(u, "wt")) {
                Files.copy(new File(path).toPath(), out);
            } catch (IOException | RuntimeException e) {
                Log.e("Tela", "the document of SaveFile was not written", e);
            }
        });
    }
}
