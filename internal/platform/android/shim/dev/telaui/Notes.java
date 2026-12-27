package dev.telaui;

import android.Manifest;
import android.app.Activity;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.graphics.BitmapFactory;
import android.os.Build;
import java.io.File;

/** The notifications of the app (notify_android.go). All runs on the main thread. */
final class Notes {
    static final int CLICKED = 0, ACTION = 1, CLOSED = 2, FAILED = 3, OFF = 4;
    static final int ALLOWED = 0, REFUSED = 1, UNANSWERED = 2;
    static final int CODE = 2; // of the question, after Sound's

    private static final String CHANNEL = "tela", NAME = "dev.telaui.note", CHOSEN = "dev.telaui.action",
            GONE = "dev.telaui.NOTE_CLOSED";

    // Of the process, as the program is, and not of an activity.
    private static boolean front; // the app is, where a question can be shown
    private static boolean asks; // once it is
    private static boolean follows; // those that the user dismisses

    private Notes() {}

    /** Asks the user, or with look only the system, whether the app may notify. */
    static void ask(Activity a, boolean look) {
        if (a.getSystemService(NotificationManager.class).areNotificationsEnabled()) {
            Shim.noteAnswer(ALLOWED);
        } else if (look || Build.VERSION.SDK_INT < 33
                || a.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) {
            Shim.noteAnswer(REFUSED);
        } else if (!front) {
            asks = true;
        } else {
            a.requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS}, CODE);
        }
    }

    /** No results is a question that went away without an answer. */
    static void answered(int[] results) {
        Shim.noteAnswer(results.length == 0 ? UNANSWERED
                : results[0] == PackageManager.PERMISSION_GRANTED ? ALLOWED : REFUSED);
    }

    static void front(Activity a, boolean is) {
        front = is;
        if (is && asks) {
            asks = false;
            ask(a, false);
        }
    }

    /** r is the request: its kind, the name, the title, the body, the icon, and the actions. */
    static void show(Context c, String[] r) {
        String name = r[1];
        NotificationManager m = c.getSystemService(NotificationManager.class);
        if (!m.areNotificationsEnabled()) {
            tell(OFF, name, "");
            return;
        }
        follow(c);
        try {
            CharSequence app = c.getApplicationInfo().loadLabel(c.getPackageManager());
            m.createNotificationChannel(new NotificationChannel(CHANNEL, app, NotificationManager.IMPORTANCE_HIGH));
            int icon = c.getApplicationInfo().icon;
            Notification.Builder b = new Notification.Builder(c, CHANNEL)
                    .setSmallIcon(icon != 0 ? icon : android.R.drawable.ic_popup_reminder)
                    .setContentTitle(r[2]).setContentText(r[3])
                    .setStyle(new Notification.BigTextStyle().bigText(r[3]))
                    .setAutoCancel(true).setContentIntent(open(c, name, ""))
                    .setDeleteIntent(PendingIntent.getBroadcast(c, 0,
                            new Intent(GONE).setPackage(c.getPackageName()).setIdentifier(name).putExtra(NAME, name),
                            PendingIntent.FLAG_IMMUTABLE));
            if (!r[4].isEmpty()) {
                b.setLargeIcon(BitmapFactory.decodeFile(r[4]));
                new File(r[4]).delete();
            }
            for (int i = 5; i + 1 < r.length; i += 2) {
                b.addAction(new Notification.Action.Builder(null, r[i + 1], open(c, name, r[i])).build());
            }
            m.notify(name, 0, b.build());
        } catch (RuntimeException e) { // too large, or too many of them
            android.util.Log.e("Tela", "a notification is not shown", e);
            tell(FAILED, name, "");
        }
    }

    /** Opens the app, and tells it what the user chose. The identifier makes each another one than the rest. */
    private static PendingIntent open(Context c, String name, String action) {
        return PendingIntent.getActivity(c, 0, new Intent(c, TelaActivity.class).setIdentifier(name + "/" + action)
                .putExtra(NAME, name).putExtra(CHOSEN, action).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_IMMUTABLE);
    }

    static void close(Context c, String name) {
        c.getSystemService(NotificationManager.class).cancel(name, 0);
    }

    /** The activity was opened with i, which may be of a notification. Go knows whether it is new. */
    static void opened(Context c, Intent i) {
        String name = i.getStringExtra(NAME), action = i.getStringExtra(CHOSEN);
        if (name != null && action != null) {
            close(c, name); // an action leaves it there
            tell(action.isEmpty() ? CLICKED : ACTION, name, action);
        }
    }

    private static void follow(Context c) {
        if (follows) {
            return;
        }
        follows = true;
        c.getApplicationContext().registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context context, Intent i) {
                String name = i.getStringExtra(NAME);
                if (name != null) {
                    tell(CLOSED, name, "");
                }
            }
        }, new IntentFilter(GONE), Build.VERSION.SDK_INT >= 33 ? Context.RECEIVER_NOT_EXPORTED : 0);
    }

    private static void tell(int how, String name, String action) {
        String text = name + "\0" + action;
        Shim.send(text, 0, text.length());
        Shim.noted(how);
    }
}
