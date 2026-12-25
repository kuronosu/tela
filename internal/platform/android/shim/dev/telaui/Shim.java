package dev.telaui;

/** The functions of libapp.so (host_android.go). All run on the main thread. */
final class Shim {
    static final int FRAME = 1, SHOW_KEYS = 2, HIDE_KEYS = 4, TEXT = 8, FINISH = 16, WRITE_CLIP = 32,
            READ_CLIP = 64, CLIP_TYPES = 128, BARS = 256, LEAVE = 512,
            FOCUS = 1024, UNFOCUS = 2048, MICROPHONE = 4096,
            AWAKE = 8192, REQUEST = 16384, NETWORK = 32768, MENU = 65536, ACCESS = 131072, CAMERA = 262144;
    static final int UPDATE_LENGTH = 0, UPDATE_ANCHOR = 1, UPDATE_CURSOR = 2, UPDATE_MARK_START = 3,
            UPDATE_MARK_END = 4, UPDATE_RESTART = 5;
    static final int DARK = 1, STILL = 2, CONTRAST = 4;
    static final int CLIP_NOTHING = 0, CLIP_OWN = 1, CLIP_TEXT = 2, CLIP_HAS_TEXT = 3;

    private Shim() {}

    static native int start(int look, float textScale);
    static native int poll();
    static native int barColor(int bottom);
    static native int menu(int what);
    static native void menuChosen(int item);
    static native void insets(int left, int top, int right, int bottom, int keyboard);
    static native int field();
    static native void surface(Object surface, int width, int height, int dpi);
    static native void vsync(long periodNs);
    static native void focus(int focused);
    static native void touch(int action, int id, float x, float y, int ageMs);
    static native int key(int code, int character, int down, int repeat, int meta);
    static native void back();
    static native void units(long four, int count);
    static native long unitsAt(int index);
    static native void edit(int seq, int taken, int head, int tail, int anchor, int cursor, int markStart, int markEnd);
    static native int take(int seq);
    static native int update(int what);
    static native int copied();
    static native void clip(int kind);
    static native void sound(int event);
    static native int awake();
    static native int request();
    static native void shared(int id, int how);
    static native void picked(int id, int how);
    static native void noteAnswer(int answer);
    static native void noted(int how);
    static native void camera(int event, int turn);
    static native void located(int id, int how, long time, int has, double latitude, double longitude,
            double altitude, float accuracy, float heading, float speed);
    static native void ciphered(int id, int how);
    static native void network(int online);
    static native void access(int on);
    static native int accessNode(int id);
    static native int accessHit(float x, float y);
    static native int accessFocus();
    static native void accessAt(int id);
    static native int accessDo(int id, int action, int a, int b);
    static native int accessEvent();

    /** Sends the units [from, to) of s, for the function called next. */
    static void send(CharSequence s, int from, int to) {
        for (int i = from; i < to; i += 4) {
            int n = Math.min(4, to - i);
            long four = 0;
            for (int j = 0; j < n; j++) {
                four |= (long) s.charAt(i + j) << (16 * j);
            }
            units(four, n);
        }
    }

    /** The text of the function called last, of so many units. */
    static String receive(int length) {
        char[] s = new char[length];
        for (int i = 0; i < length; i += 4) {
            long four = unitsAt(i);
            for (int j = i; j < Math.min(i + 4, length); j++) {
                s[j] = (char) four;
                four >>>= 16;
            }
        }
        return new String(s);
    }
}
