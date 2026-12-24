package dev.telaui;

import android.app.Activity;
import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.os.Bundle;
import android.os.MessageQueue;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.text.InputType;
import android.view.Choreographer;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.Window;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import android.view.inputmethod.InputMethodManager;
import android.widget.FrameLayout;
import java.util.TimeZone;

/**
 * The window of a Tela app: a surface that Go draws on, and the input that
 * goes to it. Go never calls Java: it signals a descriptor, and onSignal asks
 * what it wants.
 */
public final class TelaActivity extends Activity implements Choreographer.FrameCallback {
    // The program lives as long as the process, with any number of
    // activities, one after another.
    private static boolean loaded;
    // Held as it is, not as its FileDescriptor: without references its
    // finalizer closes the descriptor, and Go would signal nobody.
    private static ParcelFileDescriptor signal;

    private FrameLayout root;
    private AppView view;
    private boolean frameAsked;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        requestWindowFeature(Window.FEATURE_NO_TITLE);
        if (!loaded) {
            loaded = true;
            environment();
            System.loadLibrary("app");
        }
        int fd = Shim.start(dark(getResources().getConfiguration()));
        if (signal == null) {
            signal = ParcelFileDescriptor.adoptFd(fd);
        }
        root = new FrameLayout(this);
        view = new AppView(this);
        root.addView(view);
        // The app draws between the system's bars and over the keyboard, which
        // the platform contract does not tell it about yet.
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            Insets in = insets.getInsets(WindowInsets.Type.systemBars()
                    | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
            v.setPadding(in.left, in.top, in.right, in.bottom);
            return WindowInsets.CONSUMED;
        });
        setContentView(root);
        bars(getResources().getConfiguration());
        view.requestFocus();
        getMainLooper().getQueue().addOnFileDescriptorEventListener(signal.getFileDescriptor(),
                MessageQueue.OnFileDescriptorEventListener.EVENT_INPUT, (d, events) -> {
                    onSignal();
                    return MessageQueue.OnFileDescriptorEventListener.EVENT_INPUT;
                });
    }

    @Override
    protected void onDestroy() {
        getMainLooper().getQueue().removeOnFileDescriptorEventListener(signal.getFileDescriptor());
        super.onDestroy();
    }

    // Tela's development switches, which a debuggable app takes from the
    // intent that starts its process: am start -S --es TELA_RENDERER cpu ...
    private static final String[] SWITCHES = {"TELA_BACKEND", "TELA_DEBUG", "TELA_RENDERER",
            "TELA_GPU_DEVICE", "TELA_GPU_TRACE", "TELA_PRESENT"};

    /** What Go reads with getenv: the folders of the app and the time zone. */
    private void environment() {
        try {
            Os.setenv("HOME", getFilesDir().getPath(), true);
            Os.setenv("TMPDIR", getCacheDir().getPath(), true);
            Os.setenv("XDG_CACHE_HOME", getCacheDir().getPath(), true);
            Os.setenv("TZ", TimeZone.getDefault().getID(), true);
            if ((getApplicationInfo().flags & ApplicationInfo.FLAG_DEBUGGABLE) != 0) {
                for (String name : SWITCHES) {
                    String value = getIntent().getStringExtra(name);
                    if (value != null) {
                        Os.setenv(name, value, true);
                    }
                }
            }
        } catch (ErrnoException e) {
            throw new RuntimeException(e);
        }
    }

    private static int dark(Configuration c) {
        return (c.uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES ? 1 : 0;
    }

    private void bars(Configuration c) {
        boolean dark = dark(c) == 1;
        root.setBackgroundColor(dark ? Color.BLACK : Color.WHITE);
        int light = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
                | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
        getWindow().getInsetsController().setSystemBarsAppearance(dark ? 0 : light, light);
    }

    @Override
    public void onConfigurationChanged(Configuration c) {
        super.onConfigurationChanged(c);
        Shim.start(dark(c));
        bars(c);
    }

    @Override
    public void onWindowFocusChanged(boolean focused) {
        Shim.focus(focused ? 1 : 0);
    }

    private void onSignal() {
        int f = Shim.poll();
        if ((f & Shim.FRAME) != 0 && !frameAsked) {
            frameAsked = true;
            Choreographer.getInstance().postFrameCallback(this);
        }
        InputMethodManager keys = getSystemService(InputMethodManager.class);
        if ((f & Shim.RESTART_KEYS) != 0) {
            keys.restartInput(view);
        }
        if ((f & Shim.SHOW_KEYS) != 0) {
            view.requestFocus();
            keys.showSoftInput(view, 0);
        }
        if ((f & Shim.HIDE_KEYS) != 0) {
            keys.hideSoftInputFromWindow(view.getWindowToken(), 0);
        }
        if ((f & Shim.FINISH) != 0) {
            finishAndRemoveTask();
        }
    }

    @Override
    public void doFrame(long timeNs) {
        frameAsked = false;
        Shim.vsync((long) (1e9 / getDisplay().getRefreshRate()));
    }

    static final class AppView extends SurfaceView implements SurfaceHolder.Callback {
        AppView(Context c) {
            super(c);
            setFocusable(true);
            setFocusableInTouchMode(true);
            getHolder().addCallback(this);
        }

        @Override
        public void surfaceCreated(SurfaceHolder h) {}

        @Override
        public void surfaceChanged(SurfaceHolder h, int format, int width, int height) {
            Shim.surface(h.getSurface(), width, height, getResources().getConfiguration().densityDpi);
        }

        @Override
        public void surfaceDestroyed(SurfaceHolder h) {
            Shim.surface(null, 0, 0, 0);
        }

        // PointerAction's values.
        private static final int MOVE = 0, DOWN = 3, UP = 4, CANCEL = 5;

        @Override
        public boolean onTouchEvent(MotionEvent e) {
            int action, from = 0, to = e.getPointerCount();
            switch (e.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                case MotionEvent.ACTION_POINTER_DOWN:
                    action = DOWN;
                    from = e.getActionIndex();
                    to = from + 1;
                    break;
                case MotionEvent.ACTION_UP:
                case MotionEvent.ACTION_POINTER_UP:
                    action = UP;
                    from = e.getActionIndex();
                    to = from + 1;
                    break;
                case MotionEvent.ACTION_MOVE:
                    action = MOVE;
                    break;
                case MotionEvent.ACTION_CANCEL:
                    action = CANCEL;
                    break;
                default:
                    return false;
            }
            int age = (int) Math.max(0, SystemClock.uptimeMillis() - e.getEventTime());
            for (int i = from; i < to; i++) {
                Shim.touch(action, e.getPointerId(i), e.getX(i), e.getY(i), age);
            }
            return true;
        }

        @Override
        public boolean onKeyDown(int code, KeyEvent e) {
            return key(code, e, 1) || super.onKeyDown(code, e);
        }

        @Override
        public boolean onKeyUp(int code, KeyEvent e) {
            return key(code, e, 0) || super.onKeyUp(code, e);
        }

        private static boolean key(int code, KeyEvent e, int down) {
            if (e.isSystem()) {
                return false;
            }
            return Shim.key(code, e.getUnicodeChar(), down, e.getRepeatCount() > 0 ? 1 : 0, e.getMetaState()) != 0;
        }

        @Override
        public boolean onCheckIsTextEditor() {
            return Shim.field() >= 0;
        }

        @Override
        public InputConnection onCreateInputConnection(EditorInfo out) {
            int field = Shim.field();
            if (field < 0) {
                return null;
            }
            out.inputType = inputType(field & 255);
            out.imeOptions = EditorInfo.IME_FLAG_NO_FULLSCREEN | EditorInfo.IME_FLAG_NO_EXTRACT_UI;
            if ((field & 256) != 0) {
                out.inputType |= InputType.TYPE_TEXT_FLAG_MULTI_LINE;
            } else {
                out.imeOptions |= EditorInfo.IME_ACTION_DONE;
            }
            return new Keys(this);
        }

        /** The input type of a platform.TextPurpose. */
        private static int inputType(int purpose) {
            switch (purpose) {
                case 1:
                    return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD;
                case 2:
                    return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS;
                case 3:
                    return InputType.TYPE_CLASS_NUMBER | InputType.TYPE_NUMBER_FLAG_SIGNED | InputType.TYPE_NUMBER_FLAG_DECIMAL;
                case 4:
                    return InputType.TYPE_CLASS_PHONE;
                case 5:
                    return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI;
                default:
                    return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES;
            }
        }
    }

    /** The keyboard's edits, sent to Go as they come. */
    static final class Keys extends BaseInputConnection {
        Keys(AppView v) {
            super(v, false);
        }

        private static boolean send(CharSequence text, int kind) {
            text.codePoints().forEach(Shim::imeChar);
            Shim.ime(kind);
            return true;
        }

        @Override
        public boolean commitText(CharSequence text, int cursor) {
            return send(text, Shim.COMMIT);
        }

        @Override
        public boolean setComposingText(CharSequence text, int cursor) {
            return send(text, Shim.COMPOSE);
        }

        @Override
        public boolean finishComposingText() {
            return send("", Shim.END_COMPOSITION);
        }

        @Override
        public boolean setComposingRegion(int start, int end) {
            return false;
        }

        @Override
        public boolean deleteSurroundingText(int before, int after) {
            Shim.imeDelete(before, after);
            return true;
        }

        @Override
        public boolean performEditorAction(int action) {
            return send("\n", Shim.COMMIT);
        }
    }
}
