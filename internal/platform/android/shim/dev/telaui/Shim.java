package dev.telaui;

/** The functions of libapp.so (host_android.go). All run on the main thread. */
final class Shim {
    static final int FRAME = 1, SHOW_KEYS = 2, HIDE_KEYS = 4, RESTART_KEYS = 8, FINISH = 16;
    static final int COMMIT = 0, COMPOSE = 1, END_COMPOSITION = 2;

    private Shim() {}

    static native int start(int dark);
    static native int poll();
    static native int field();
    static native void surface(Object surface, int width, int height, int dpi);
    static native void vsync(long periodNs);
    static native void focus(int focused);
    static native void touch(int action, int id, float x, float y, int ageMs);
    static native int key(int code, int character, int down, int repeat, int meta);
    static native void imeChar(int codePoint);
    static native void ime(int kind);
    static native void imeDelete(int before, int after);
}
