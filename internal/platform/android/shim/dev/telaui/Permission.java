package dev.telaui;

import android.app.Activity;
import android.content.Context;
import android.content.pm.PackageManager;
import java.util.ArrayDeque;
import java.util.Arrays;
import java.util.List;

/**
 * Asks the user for permissions, one question after another: Android answers a
 * question at once with nothing while another one is on the screen. All runs on
 * the main thread.
 */
final class Permission {
    static final int CODE = 3; // of the questions, after Sound's and Notes'

    private static final class Question {
        String[] names;
        Runnable then;
        boolean again; // it went away without an answer once
    }

    // Of the process, as the program is, and not of an activity.
    private static final ArrayDeque<Question> waiting = new ArrayDeque<>();
    private static boolean front; // the app is, where a question can be shown
    private static boolean asking; // the first one of waiting

    private Permission() {}

    static boolean has(Context c, String name) {
        return c.checkSelfPermission(name) == PackageManager.PERMISSION_GRANTED;
    }

    /** Whether the manifest has the permission: without it the answer is no and the user sees nothing. */
    static boolean declared(Context c, String name) {
        try {
            String[] all = c.getPackageManager().getPackageInfo(c.getPackageName(), PackageManager.GET_PERMISSIONS)
                    .requestedPermissions;
            List<String> names = all == null ? List.of() : Arrays.asList(all);
            return names.contains(name);
        } catch (PackageManager.NameNotFoundException e) {
            return false;
        }
    }

    /** Asks, once the app is in front, and runs then after the answer, which has tells. */
    static void ask(Activity a, Runnable then, String... names) {
        Question q = new Question();
        q.names = names;
        q.then = then;
        waiting.add(q);
        next(a);
    }

    private static void next(Activity a) {
        if (front && !asking && !waiting.isEmpty()) {
            asking = true;
            a.requestPermissions(waiting.peek().names, CODE);
        }
    }

    static void front(Activity a, boolean is) {
        front = is;
        if (is) {
            next(a);
        }
    }

    /** No results is a question that went away without an answer: it is asked again once. */
    static void answered(Activity a, int[] results) {
        asking = false;
        Question q = waiting.peek();
        if (q == null) {
            return;
        }
        if (results.length == 0 && !q.again) {
            q.again = true;
            front = false; // until the other question is gone, and onResume runs
            return;
        }
        waiting.remove();
        q.then.run();
        next(a);
    }

    /** The activity ended, and with it the question. */
    static void gone() {
        asking = false;
        front = false;
    }
}
