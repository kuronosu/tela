package dev.telaui;

import android.Manifest;
import android.app.Activity;
import android.content.Context;
import android.hardware.display.DisplayManager;
import android.os.Handler;
import android.os.Looper;
import android.view.Display;

/**
 * What Android tells of the camera only in Java: the permission and how the
 * screen is turned. The program uses the NDK's camera on its own. All runs on
 * the main thread.
 */
final class Camera {
    // androidcamera.Event's values. The rest is told with Sound's.
    static final int ALLOWED = 0, DENIED = 1, UNDECLARED = 2, TURNED = 3;

    private static DisplayManager screens; // of the process, as the program is

    private Camera() {}

    /** Asks the user, unless the answer is known. */
    static void ask(Activity a) {
        follow(a);
        if (Permission.has(a, Manifest.permission.CAMERA)) {
            tell(ALLOWED);
        } else if (!Permission.declared(a, Manifest.permission.CAMERA)) {
            tell(UNDECLARED);
        } else {
            Permission.ask(a, () -> tell(Permission.has(a, Manifest.permission.CAMERA) ? ALLOWED : DENIED),
                    Manifest.permission.CAMERA);
        }
    }

    /** Also from one side to the other, of which the activity is not told. */
    private static void follow(Context activity) {
        if (screens != null) {
            return;
        }
        screens = activity.getApplicationContext().getSystemService(DisplayManager.class);
        screens.registerDisplayListener(new DisplayManager.DisplayListener() {
            @Override
            public void onDisplayAdded(int id) {}

            @Override
            public void onDisplayRemoved(int id) {}

            @Override
            public void onDisplayChanged(int id) {
                if (id == Display.DEFAULT_DISPLAY) {
                    tell(TURNED);
                }
            }
        }, new Handler(Looper.getMainLooper()));
    }

    private static void tell(int event) {
        Display d = screens.getDisplay(Display.DEFAULT_DISPLAY);
        Shim.camera(event, d == null ? 0 : d.getRotation());
    }
}
