package dev.telaui;

import android.animation.ValueAnimator;
import android.app.Activity;
import android.app.UiModeManager;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ApplicationInfo;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.media.AudioManager;
import android.os.Build;
import android.os.Bundle;
import android.os.MessageQueue;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.view.Choreographer;
import android.view.KeyCharacterMap;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.Window;
import android.view.WindowInsets;
import android.view.WindowInsetsAnimation;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityNodeProvider;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import android.view.inputmethod.InputMethodManager;
import android.widget.FrameLayout;
import android.window.OnBackInvokedDispatcher;
import java.util.List;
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
        int fd = start(getResources().getConfiguration());
        if (signal == null) {
            signal = ParcelFileDescriptor.adoptFd(fd);
        }
        root = new FrameLayout(this);
        view = new AppView(this);
        root.addView(view);
        // The surface has the whole screen, and Go keeps the content out of
        // what the system has over it.
        KeyboardMove move = new KeyboardMove();
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            if (!move.on) { // then onProgress tells, and not where it ends
                insets(insets);
            }
            return WindowInsets.CONSUMED;
        });
        root.setWindowInsetsAnimationCallback(move);
        setContentView(root);
        getWindow().setDecorFitsSystemWindows(false);
        WindowManager.LayoutParams p = getWindow().getAttributes();
        p.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS;
        getWindow().setAttributes(p);
        // The bars show the app. Without this, Android 15 puts a veil of its
        // own behind the buttons, and earlier ones their bars' colors.
        getWindow().setNavigationBarContrastEnforced(false);
        getWindow().setStatusBarColor(Color.TRANSPARENT);
        getWindow().setNavigationBarColor(Color.TRANSPARENT);
        bars(getResources().getConfiguration());
        awake();
        view.requestFocus();
        setVolumeControlStream(AudioManager.STREAM_MUSIC);
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    OnBackInvokedDispatcher.PRIORITY_DEFAULT, Shim::back);
        }
        getMainLooper().getQueue().addOnFileDescriptorEventListener(signal.getFileDescriptor(),
                MessageQueue.OnFileDescriptorEventListener.EVENT_INPUT, (d, events) -> {
                    onSignal();
                    return MessageQueue.OnFileDescriptorEventListener.EVENT_INPUT;
                });
        Notes.opened(this, getIntent());
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        Notes.opened(this, i);
    }

    /** Back before Android 13. */
    @Override
    public void onBackPressed() {
        Shim.back();
    }

    @Override
    protected void onStart() {
        super.onStart();
        start(getResources().getConfiguration()); // no other call tells of animations
        Shim.sound(Sound.SHOWN);
        Locate.shown(true);
    }

    @Override
    protected void onResume() {
        super.onResume();
        Notes.front(this, true);
        Permission.front(this, true);
    }

    @Override
    protected void onPause() {
        Permission.front(this, false);
        Notes.front(this, false);
        super.onPause();
    }

    @Override
    protected void onStop() {
        Locate.shown(false);
        Shim.sound(Sound.HIDDEN);
        super.onStop();
    }

    @Override
    public void onRequestPermissionsResult(int request, String[] permissions, int[] results) {
        if (request == Notes.CODE) {
            Notes.answered(results);
        } else if (request == Permission.CODE) {
            Permission.answered(this, results);
        } else {
            Sound.answered(results);
        }
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        if (request == Share.CODE) {
            Share.closed();
        } else {
            Documents.closed(this, request, result, data);
        }
    }

    private boolean ended; // the program

    @Override
    protected void onDestroy() {
        if (isFinishing()) { // nobody would tell
            Share.closed();
            Documents.gone();
            Permission.gone();
        }
        getMainLooper().getQueue().removeOnFileDescriptorEventListener(signal.getFileDescriptor());
        super.onDestroy();
        if (ended) {
            System.exit(0); // Android would open the app again in this process, where main ran
        }
    }

    // Tela's development switches, which a debuggable app takes from the
    // intent that starts its process: am start -S --es TELA_RENDERER cpu ...
    private static final String[] SWITCHES = {"TELA_BACKEND", "TELA_DEBUG", "TELA_RENDERER",
            "TELA_GPU_DEVICE", "TELA_GPU_TRACE", "TELA_PRESENT"};

    /** What Go reads with getenv: the folders of the app, its language and the time zone. */
    private void environment() {
        try {
            Os.setenv("HOME", getFilesDir().getPath(), true);
            Os.setenv("TMPDIR", getCacheDir().getPath(), true);
            Os.setenv("XDG_CACHE_HOME", getCacheDir().getPath(), true);
            Os.setenv("LANG", getResources().getConfiguration().getLocales().get(0).toLanguageTag(), true);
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

    /** Starts the program, or gives it the settings there are now. */
    private int start(Configuration c) {
        int look = dark(c) * Shim.DARK;
        if (!ValueAnimator.areAnimatorsEnabled()) {
            look |= Shim.STILL;
        }
        if (Build.VERSION.SDK_INT >= 34 && getSystemService(UiModeManager.class).getContrast() >= 1) {
            look |= Shim.CONTRAST;
        }
        return Shim.start(look, c.fontScale);
    }

    /** The icons of the system's bars, over the colors that the app has there once it has some. */
    private void bars(Configuration c) {
        int none = dark(c) == 1 ? Color.BLACK : Color.WHITE;
        int top = Shim.barColor(0), bottom = Shim.barColor(1);
        root.setBackgroundColor(top == 0 ? none : top); // until the surface has a frame
        int status = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS;
        int buttons = WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
        getWindow().getInsetsController().setSystemBarsAppearance(
                (light(top == 0 ? none : top) ? status : 0) | (light(bottom == 0 ? none : bottom) ? buttons : 0),
                status | buttons);
    }

    private void awake() {
        getWindow().setFlags(Shim.awake() != 0 ? WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON : 0,
                WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    }

    /** platform.LightColor. */
    private static boolean light(int color) {
        return 299 * Color.red(color) + 587 * Color.green(color) + 114 * Color.blue(color) >= 128000;
    }

    /** Tells Go what the system has over the window. */
    private static void insets(WindowInsets w) {
        Insets in = w.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
        Shim.insets(in.left, in.top, in.right, in.bottom, w.getInsets(WindowInsets.Type.ime()).bottom);
    }

    /** Follows the keyboard on its way in or out. */
    private final class KeyboardMove extends WindowInsetsAnimation.Callback {
        boolean on;

        KeyboardMove() {
            super(DISPATCH_MODE_STOP);
        }

        @Override
        public void onPrepare(WindowInsetsAnimation a) {
            on |= (a.getTypeMask() & WindowInsets.Type.ime()) != 0;
        }

        @Override
        public WindowInsets onProgress(WindowInsets w, List<WindowInsetsAnimation> running) {
            if (on) {
                insets(w);
            }
            return w;
        }

        @Override
        public void onEnd(WindowInsetsAnimation a) {
            if ((a.getTypeMask() & WindowInsets.Type.ime()) != 0) {
                on = false;
                WindowInsets w = root.getRootWindowInsets();
                if (w != null) {
                    insets(w);
                }
            }
        }
    }

    @Override
    public void onConfigurationChanged(Configuration c) {
        super.onConfigurationChanged(c);
        start(c);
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
        if ((f & Shim.TEXT) != 0) {
            view.field.update();
        }
        if ((f & Shim.SHOW_KEYS) != 0) {
            view.requestFocus();
            keys.showSoftInput(view, 0);
        }
        if ((f & Shim.HIDE_KEYS) != 0) {
            keys.hideSoftInputFromWindow(view.getWindowToken(), 0);
        }
        if ((f & Shim.WRITE_CLIP) != 0) {
            Clip.write(this);
        }
        if ((f & (Shim.READ_CLIP | Shim.CLIP_TYPES)) != 0) {
            Clip.read(this, (f & Shim.READ_CLIP) != 0);
        }
        if ((f & Shim.BARS) != 0) {
            bars(getResources().getConfiguration());
        }
        if ((f & Shim.MENU) != 0) {
            view.menu.update();
        }
        if ((f & Shim.ACCESS) != 0) {
            view.access.events();
        }
        if ((f & Shim.LEAVE) != 0) {
            moveTaskToBack(true);
        }
        if ((f & Shim.UNFOCUS) != 0) {
            Sound.unfocus(this);
        }
        if ((f & Shim.FOCUS) != 0) {
            Sound.focus(this);
        }
        if ((f & Shim.CAMERA) != 0) {
            Camera.ask(this);
        }
        if ((f & Shim.MICROPHONE) != 0) {
            Sound.microphone(this);
        }
        if ((f & Shim.AWAKE) != 0) {
            awake();
        }
        if ((f & Shim.NETWORK) != 0) {
            Services.network(this);
        }
        if ((f & Shim.REQUEST) != 0) {
            Services.requests(this);
        }
        if ((f & Shim.FINISH) != 0) {
            ended = true;
            finishAndRemoveTask();
        }
    }

    @Override
    public void doFrame(long timeNs) {
        frameAsked = false;
        Shim.vsync((long) (1e9 / getDisplay().getRefreshRate()));
    }

    static final class AppView extends SurfaceView implements SurfaceHolder.Callback {
        final TextField field = new TextField(this);
        final EditMenu menu = new EditMenu(this);
        final Access access = new Access(this);
        private int accent; // of a key that puts it on the next one

        AppView(Context c) {
            super(c);
            setFocusable(true);
            setFocusableInTouchMode(true);
            getHolder().addCallback(this);
        }

        @Override
        protected void onAttachedToWindow() {
            super.onAttachedToWindow();
            access.attach();
        }

        @Override
        protected void onDetachedFromWindow() {
            access.detach();
            super.onDetachedFromWindow();
        }

        @Override
        public AccessibilityNodeProvider getAccessibilityNodeProvider() {
            return access;
        }

        @Override
        public boolean dispatchHoverEvent(MotionEvent e) {
            return access.hover(e) || super.dispatchHoverEvent(e);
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

        private boolean key(int code, KeyEvent e, int down) {
            if (e.isSystem()) {
                return false;
            }
            if (down == 1 && !KeyEvent.isModifierKey(code)) {
                field.finish();
            }
            // With Ctrl or Meta a key writes nothing; Go wants its letter.
            int meta = e.getMetaState();
            int c = e.getUnicodeChar(meta & ~(KeyEvent.META_CTRL_MASK | KeyEvent.META_META_MASK));
            if ((meta & KeyEvent.META_ALT_MASK) != 0 && c != 0 && c != e.getUnicodeChar(meta
                    & ~(KeyEvent.META_CTRL_MASK | KeyEvent.META_META_MASK | KeyEvent.META_ALT_MASK))) {
                meta &= ~KeyEvent.META_ALT_MASK; // Alt chose the character
            }
            if ((c & KeyCharacterMap.COMBINING_ACCENT) != 0) {
                if (down == 1) {
                    accent = c & KeyCharacterMap.COMBINING_ACCENT_MASK;
                }
                c = -1;
            } else if (accent != 0 && c != 0 && down == 1) {
                int with = KeyCharacterMap.getDeadChar(accent, c);
                accent = 0;
                if (with != 0) {
                    c = with;
                }
            }
            return Shim.key(code, c, down, e.getRepeatCount() > 0 ? 1 : 0, meta) != 0;
        }

        @Override
        public boolean onCheckIsTextEditor() {
            return Shim.field() >= 0;
        }

        @Override
        public InputConnection onCreateInputConnection(EditorInfo out) {
            return field.connect(out);
        }
    }
}
