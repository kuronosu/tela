package dev.telaui;

import android.Manifest;
import android.app.Activity;
import android.content.Context;
import android.location.Location;
import android.location.LocationListener;
import android.location.LocationManager;
import android.location.LocationRequest;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Where the device is (location_android.go), for each request of Go until it
 * stops it. The system looks for it only while the app is on the screen. A
 * position is written nowhere. All runs on the main thread.
 */
final class Locate implements LocationListener {
    static final int FOUND = 0, DENIED = 1, OFF = 2, UNAVAILABLE = 3, UNDECLARED = 4;
    static final int ALTITUDE = 1, HEADING = 2, SPEED = 4;

    private static final long PATIENCE = 30_000; // for the first position, then it says so and goes on
    private static final Map<Integer, Locate> all = new HashMap<>();
    private static final Handler main = new Handler(Looper.getMainLooper());
    private static boolean shown = true; // the app is on the screen
    private static boolean askedPrecise; // the user chose between exact and not

    private final int id;
    private final boolean precise;
    private final Context context;
    private final LocationManager manager;
    private final Runnable late = () -> tell(UNAVAILABLE, null);
    private boolean ready; // the user allows it
    private boolean on;

    private Locate(Context c, int id, boolean precise) {
        this.id = id;
        this.precise = precise;
        context = c.getApplicationContext();
        manager = context.getSystemService(LocationManager.class);
    }

    static void start(Activity a, int id, boolean precise) {
        Locate l = new Locate(a, id, precise);
        all.put(id, l);
        boolean fine = Permission.has(a, Manifest.permission.ACCESS_FINE_LOCATION);
        boolean coarse = Permission.has(a, Manifest.permission.ACCESS_COARSE_LOCATION);
        if (!Permission.declared(a, Manifest.permission.ACCESS_COARSE_LOCATION)) {
            l.end(UNDECLARED);
        } else if (!l.manager.isLocationEnabled()) {
            l.end(OFF); // or the user would allow it for nothing
        } else if (fine || coarse && (!precise || askedPrecise)) {
            l.allowed();
        } else if (precise) {
            askedPrecise = true;
            // Android 12 and later let the user give only the approximate one, and
            // take a question for the exact one alone as an error.
            Permission.ask(a, l::allowed, Manifest.permission.ACCESS_FINE_LOCATION,
                    Manifest.permission.ACCESS_COARSE_LOCATION);
        } else {
            Permission.ask(a, l::allowed, Manifest.permission.ACCESS_COARSE_LOCATION);
        }
    }

    static void stop(int id) {
        Locate l = all.remove(id);
        if (l != null) {
            l.pause();
        }
    }

    /** The app came to the screen or left it. */
    static void shown(boolean is) {
        shown = is;
        for (Locate l : new ArrayList<>(all.values())) {
            if (!is) {
                l.pause();
            } else if (l.ready) {
                l.allowed();
            }
        }
    }

    /** The user answered, or did before. */
    private void allowed() {
        if (all.get(id) != this) {
            return; // stopped meanwhile
        }
        if (!Permission.has(context, Manifest.permission.ACCESS_COARSE_LOCATION)) {
            end(DENIED);
            return;
        }
        ready = true;
        if (!shown || on) {
            return;
        }
        if (!manager.isLocationEnabled()) {
            end(OFF);
            return;
        }
        String provider = provider();
        if (provider == null) {
            tell(UNAVAILABLE, null); // onStart looks again
            return;
        }
        try {
            manager.requestLocationUpdates(provider, new LocationRequest.Builder(precise ? 1000 : 10_000)
                    .setQuality(precise ? LocationRequest.QUALITY_HIGH_ACCURACY
                            : LocationRequest.QUALITY_BALANCED_POWER_ACCURACY).build(),
                    context.getMainExecutor(), this);
            on = true;
            main.postDelayed(late, PATIENCE);
        } catch (SecurityException e) { // one that wants the exact permission
            Log.w("Tela", "no location from " + provider + ": " + e.getMessage());
            tell(UNAVAILABLE, null);
        }
    }

    /** The one that uses all the others, or else the best there is on. */
    private String provider() {
        List<String> names = new ArrayList<>(List.of(LocationManager.FUSED_PROVIDER));
        if (Permission.has(context, Manifest.permission.ACCESS_FINE_LOCATION)) {
            names.add(precise ? LocationManager.GPS_PROVIDER : LocationManager.NETWORK_PROVIDER);
            names.add(precise ? LocationManager.NETWORK_PROVIDER : LocationManager.GPS_PROVIDER);
        } else {
            names.add(LocationManager.NETWORK_PROVIDER);
        }
        for (String name : names) {
            if (manager.hasProvider(name) && manager.isProviderEnabled(name)) {
                return name;
            }
        }
        return null;
    }

    private void pause() {
        if (on) {
            on = false;
            manager.removeUpdates(this);
        }
        main.removeCallbacks(late);
    }

    /** Tells an error after which nothing follows. */
    private void end(int how) {
        stop(id);
        tell(how, null);
    }

    @Override
    public void onLocationChanged(Location at) {
        if (on) {
            main.removeCallbacks(late);
            tell(FOUND, at);
        }
    }

    @Override
    public void onProviderDisabled(String provider) {
        if (on) {
            pause();
            allowed(); // with another, or the end when the user turned the location off
        }
    }

    private void tell(int how, Location at) {
        if (at == null) {
            Shim.located(id, how, 0, 0, 0, 0, 0, 0, 0, 0);
            return;
        }
        int has = (at.hasAltitude() ? ALTITUDE : 0) | (at.hasBearing() ? HEADING : 0) | (at.hasSpeed() ? SPEED : 0);
        Shim.located(id, how, at.getTime(), has, at.getLatitude(), at.getLongitude(), at.getAltitude(),
                at.hasAccuracy() ? at.getAccuracy() : Float.NaN, at.getBearing(), at.getSpeed());
    }
}
