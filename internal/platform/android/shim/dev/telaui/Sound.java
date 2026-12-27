package dev.telaui;

import android.Manifest;
import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.media.AudioAttributes;
import android.media.AudioFocusRequest;
import android.media.AudioManager;

/**
 * What Android tells of the sound only in Java: the audio focus, the headphones
 * that go away, and the permission for the microphone. The program plays with
 * AAudio on its own. All runs on the main thread.
 */
final class Sound {
    // androidsound.Event's values.
    static final int GAINED = 0, REFUSED = 1, LOST = 2, PAUSED = 3, NOISY = 4, HIDDEN = 5, SHOWN = 6,
            ALLOWED = 7, DENIED = 8;

    // Of the process, as the program is, and not of an activity.
    private static AudioFocusRequest request;

    private Sound() {}

    static void focus(Context activity) {
        Context c = activity.getApplicationContext();
        if (request == null) {
            // The system plays the app lower by itself during a notification
            // (LOSS_TRANSIENT_CAN_DUCK), so that one is not told.
            request = new AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                    .setAudioAttributes(new AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_MEDIA)
                            .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
                    .setOnAudioFocusChangeListener(Sound::changed).build();
            c.registerReceiver(new BroadcastReceiver() {
                @Override
                public void onReceive(Context context, Intent intent) {
                    Shim.sound(NOISY);
                }
            }, new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY));
        }
        int got = c.getSystemService(AudioManager.class).requestAudioFocus(request);
        Shim.sound(got == AudioManager.AUDIOFOCUS_REQUEST_GRANTED ? GAINED : REFUSED);
    }

    static void unfocus(Context activity) {
        if (request != null) {
            activity.getApplicationContext().getSystemService(AudioManager.class).abandonAudioFocusRequest(request);
        }
    }

    private static void changed(int change) {
        switch (change) {
            case AudioManager.AUDIOFOCUS_GAIN:
                Shim.sound(GAINED);
                break;
            case AudioManager.AUDIOFOCUS_LOSS:
                Shim.sound(LOST);
                break;
            case AudioManager.AUDIOFOCUS_LOSS_TRANSIENT:
                Shim.sound(PAUSED);
                break;
            default:
                break;
        }
    }

    /** Asks the user, unless the answer is known. */
    static void microphone(Activity a) {
        if (a.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            Shim.sound(ALLOWED);
        } else {
            a.requestPermissions(new String[] {Manifest.permission.RECORD_AUDIO}, 1);
        }
    }

    /** No results is a question that went away without an answer. */
    static void answered(int[] results) {
        Shim.sound(results.length > 0 && results[0] == PackageManager.PERMISSION_GRANTED ? ALLOWED : DENIED);
    }
}
