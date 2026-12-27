package dev.telaui;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import java.util.Arrays;

/** What Go asks of other apps and of the system (desktop_android.go). All runs on the main thread. */
final class Services {
    private static boolean follows; // of the process, as the program is

    private Services() {}

    static void requests(Activity a) {
        for (int n; (n = Shim.request()) > 0; ) {
            String[] r = Shim.receive(n).split("\0", -1);
            switch (r[0]) {
                case "open":
                    view(a, new Intent(Intent.ACTION_VIEW, Uri.parse(r[1])));
                    break;
                case "view":
                    view(a, new Intent(Intent.ACTION_VIEW).setDataAndType(Files.uri(a, r[1]), Files.type(r[1]))
                            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION));
                    break;
                case "share":
                    Share.open(a, Integer.parseInt(r[1]), r[2], r[3], Arrays.asList(r).subList(4, r.length));
                    break;
                case "pick":
                    Documents.pick(a, Integer.parseInt(r[1]), r[2], r[3].equals("1"), Arrays.asList(r).subList(4, r.length));
                    break;
                case "create":
                    Documents.create(a, Integer.parseInt(r[1]), r[3]);
                    break;
                case "write":
                    Documents.write(a, Integer.parseInt(r[1]), r[2]);
                    break;
                case "ask":
                    Notes.ask(a, r[1].equals("1"));
                    break;
                case "note":
                    Notes.show(a, r);
                    break;
                case "locate":
                    Locate.start(a, Integer.parseInt(r[1]), r[2].equals("1"));
                    break;
                case "unlocate":
                    Locate.stop(Integer.parseInt(r[1]));
                    break;
                case "unnote":
                    Notes.close(a, r[1]);
                    break;
                case "seal":
                case "unseal":
                    Secrets.run(r[0].equals("seal"), Integer.parseInt(r[1]), r[2], r[3]);
                    break;
                default:
                    break;
            }
        }
    }

    private static void view(Activity a, Intent i) {
        try {
            a.startActivity(i);
        } catch (RuntimeException e) { // no app has the scheme or the type, or it is not for others
            Log.w("Tela", "nothing opens it: " + e.getMessage());
        }
    }

    /** Tells whether there is a network, now and whenever it changes. */
    static void network(Context activity) {
        if (follows) {
            return;
        }
        follows = true;
        ConnectivityManager m = activity.getApplicationContext().getSystemService(ConnectivityManager.class);
        try {
            // Without a network the callback says nothing at first.
            Shim.network(m.getActiveNetwork() != null ? 1 : 0);
            m.registerDefaultNetworkCallback(new ConnectivityManager.NetworkCallback() {
                // Not onBlockedStatusChanged: Android keeps an app in the background
                // from the network, which would be offline each time the user leaves.
                @Override
                public void onAvailable(Network n) {
                    Shim.network(1);
                }

                @Override
                public void onLost(Network n) {
                    Shim.network(0);
                }
            }, new Handler(Looper.getMainLooper()));
        } catch (RuntimeException e) { // an app's manifest without ACCESS_NETWORK_STATE
            Log.e("Tela", "the network is not followed", e);
        }
    }
}
