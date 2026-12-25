package dev.telaui;

import android.content.Context;
import android.graphics.Rect;
import android.os.Build;
import android.os.Bundle;
import android.os.SystemClock;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.style.LocaleSpan;
import android.view.MotionEvent;
import android.view.View;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityManager;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction;
import android.view.accessibility.AccessibilityNodeInfo.CollectionInfo;
import android.view.accessibility.AccessibilityNodeInfo.CollectionItemInfo;
import android.view.accessibility.AccessibilityNodeInfo.RangeInfo;
import android.view.accessibility.AccessibilityNodeProvider;
import java.util.Locale;

/**
 * The virtual views that TalkBack goes through. Go decides what they are: a
 * record of it (access.go) has the numbers and the texts that this class puts
 * where Android wants them, in the same order.
 */
final class Access extends AccessibilityNodeProvider {
    private static final int NONE = 0; // also the view of all in a record
    // The flags of a node.
    private static final int ENABLED = 1, STOP = 2, FOCUSABLE = 4, FOCUSED = 8, SELECTED = 16, HEADING = 32,
            PASSWORD = 64, EDITABLE = 128, MULTILINE = 256, INVALID = 512, REQUIRED = 1024, VISIBLE = 2048,
            MODAL = 4096, IMAGE = 8192;
    // The kinds of events.
    private static final int SCREEN = 1, FOCUS = 2, SCROLL = 3, TEXT = 4, SELECT = 5, MOVE = 6, SAY = 7, STATE = 8,
            GONE = 9, CHANGED = 10;
    private static final int TRUE = 2, MIXED = 3; // platform.AccessToggle
    private static final int REST_MS = 100; // between two notices that the nodes changed, as in View

    private final View view;
    private final AccessibilityManager manager;
    private final AccessibilityManager.AccessibilityStateChangeListener listener = on -> Shim.access(on ? 1 : 0);
    private int at; // where TalkBack is
    private int hovered; // what is under the finger
    private boolean changed; // a notice waits
    private long told;

    // The record that is read.
    private String record;
    private int next;

    Access(View view) {
        this.view = view;
        manager = view.getContext().getSystemService(AccessibilityManager.class);
    }

    void attach() {
        manager.addAccessibilityStateChangeListener(listener);
        Shim.access(manager.isEnabled() ? 1 : 0);
    }

    void detach() {
        manager.removeAccessibilityStateChangeListener(listener);
        Shim.access(0);
    }

    private boolean read(int length) {
        record = length > 0 ? Shim.receive(length) : null;
        next = 0;
        return record != null;
    }

    private int num() {
        next += 2;
        return record.charAt(next - 2) << 16 | record.charAt(next - 1);
    }

    private String text() {
        int n = num();
        next += n;
        return record.substring(next - n, next);
    }

    @Override
    public AccessibilityNodeInfo createAccessibilityNodeInfo(int id) {
        if (id == HOST_VIEW_ID) {
            AccessibilityNodeInfo info = AccessibilityNodeInfo.obtain(view);
            view.onInitializeAccessibilityNodeInfo(info);
            if (read(Shim.accessNode(NONE))) {
                for (int n = num(); n > 0; n--) {
                    info.addChild(view, num());
                }
                actions(info);
            }
            return info;
        }
        if (!read(Shim.accessNode(id))) {
            return null;
        }
        AccessibilityNodeInfo info = AccessibilityNodeInfo.obtain(view, id);
        info.setPackageName(view.getContext().getPackageName());
        int parent = num();
        if (parent == NONE) {
            info.setParent(view);
        } else {
            info.setParent(view, parent);
        }
        for (int n = num(); n > 0; n--) {
            info.addChild(view, num());
        }
        info.setClassName(text());
        Rect r = new Rect(num(), num(), num(), num());
        info.setBoundsInParent(r);
        int[] origin = new int[2];
        view.getLocationOnScreen(origin);
        r.offset(origin[0], origin[1]);
        info.setBoundsInScreen(r);

        int flags = num();
        boolean stop = (flags & STOP) != 0;
        info.setEnabled((flags & ENABLED) != 0);
        info.setScreenReaderFocusable(stop);
        info.setFocusable((flags & FOCUSABLE) != 0);
        info.setFocused((flags & FOCUSED) != 0);
        info.setSelected((flags & SELECTED) != 0);
        info.setHeading((flags & HEADING) != 0);
        info.setPassword((flags & PASSWORD) != 0);
        info.setEditable((flags & EDITABLE) != 0);
        info.setMultiLine((flags & MULTILINE) != 0);
        info.setVisibleToUser((flags & VISIBLE) != 0 && view.isShown());
        info.setImportantForAccessibility(true);
        info.setAccessibilityFocused(id == at);

        String label = text(), value = text(), hint = text(), state = text(), required = text(), wrong = text();
        String language = text();
        if ((flags & REQUIRED) != 0) {
            if (Build.VERSION.SDK_INT >= 36) {
                info.setFieldRequired(true);
            } else {
                hint = join(required, hint);
            }
        }
        if ((flags & INVALID) != 0) {
            info.setContentInvalid(true);
            info.setError(wrong);
        }
        if ("android.widget.EditText".contentEquals(info.getClassName())) {
            info.setText(value);
            info.setHintText(spoken(join(label, hint), language));
            info.setShowingHintText(value.isEmpty());
        } else if (stop) {
            if ((flags & IMAGE) == 0) {
                info.setText(spoken(label, language));
            }
            if (!hint.isEmpty() && Build.VERSION.SDK_INT >= 36) {
                info.setSupplementalDescription(spoken(hint, language));
            } else if (!hint.isEmpty() || (flags & IMAGE) != 0) {
                info.setContentDescription(spoken(join(label, hint), language));
            }
        } else if (!label.isEmpty()) {
            if ((flags & MODAL) != 0) {
                info.setPaneTitle(label);
            } else if (Build.VERSION.SDK_INT >= 34) {
                info.setContainerTitle(label);
            }
        }
        if (!state.isEmpty()) {
            info.setStateDescription(state);
        }
        int from = num(), to = num();
        if (from >= 0) {
            info.setTextSelection(from, to);
            info.setMovementGranularities(AccessibilityNodeInfo.MOVEMENT_GRANULARITY_CHARACTER
                    | AccessibilityNodeInfo.MOVEMENT_GRANULARITY_WORD);
        }

        int toggle = num();
        if (toggle != 0) {
            info.setCheckable(true);
            if (Build.VERSION.SDK_INT >= 36) {
                info.setChecked(toggle == TRUE ? AccessibilityNodeInfo.CHECKED_STATE_TRUE
                        : toggle == MIXED ? AccessibilityNodeInfo.CHECKED_STATE_PARTIAL
                        : AccessibilityNodeInfo.CHECKED_STATE_FALSE);
            } else {
                info.setChecked(toggle == TRUE);
            }
        }
        int expanded = num();
        if (expanded != 0 && Build.VERSION.SDK_INT >= 36) {
            info.setExpandedState(expanded == TRUE ? AccessibilityNodeInfo.EXPANDED_STATE_FULL
                    : AccessibilityNodeInfo.EXPANDED_STATE_COLLAPSED);
        }
        boolean range = num() != 0;
        float min = Float.intBitsToFloat(num()), max = Float.intBitsToFloat(num()), now = Float.intBitsToFloat(num());
        if (range) {
            info.setRangeInfo(RangeInfo.obtain(RangeInfo.RANGE_TYPE_FLOAT, min, max, now));
        }
        int place = num(), size = num();
        boolean several = num() != 0;
        if (place > 0) {
            info.setCollectionItemInfo(CollectionItemInfo.obtain(place - 1, 1, 0, 1, (flags & HEADING) != 0,
                    (flags & SELECTED) != 0));
        }
        if (size > 0) {
            info.setCollectionInfo(CollectionInfo.obtain(size, 1, false, several
                    ? CollectionInfo.SELECTION_MODE_MULTIPLE : CollectionInfo.SELECTION_MODE_NONE));
        }
        actions(info);
        info.addAction(id == at ? AccessibilityAction.ACTION_CLEAR_ACCESSIBILITY_FOCUS
                : AccessibilityAction.ACTION_ACCESSIBILITY_FOCUS);
        return info;
    }

    private void actions(AccessibilityNodeInfo info) {
        for (int n = num(); n > 0; n--) {
            int action = num();
            info.addAction(new AccessibilityAction(action, null));
            if (action == AccessibilityNodeInfo.ACTION_CLICK) {
                info.setClickable(true);
            } else if (action == AccessibilityNodeInfo.ACTION_LONG_CLICK) {
                info.setLongClickable(true);
            } else if (action == AccessibilityNodeInfo.ACTION_SCROLL_FORWARD
                    || action == AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD) {
                info.setScrollable(!"android.widget.SeekBar".contentEquals(info.getClassName()));
            }
        }
    }

    private static String join(String a, String b) {
        return a.isEmpty() ? b : b.isEmpty() ? a : a + ", " + b;
    }

    /** A text in its language, "" for the phone's. */
    private static CharSequence spoken(String s, String language) {
        if (language.isEmpty() || s.isEmpty()) {
            return s;
        }
        SpannableString out = new SpannableString(s);
        out.setSpan(new LocaleSpan(Locale.forLanguageTag(language)), 0, s.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        return out;
    }

    @Override
    public AccessibilityNodeInfo findFocus(int focus) {
        int id = focus == AccessibilityNodeInfo.FOCUS_INPUT ? Shim.accessFocus() : at;
        return id == NONE ? null : createAccessibilityNodeInfo(id);
    }

    @Override
    public boolean performAction(int id, int action, Bundle args) {
        int node = id == HOST_VIEW_ID ? NONE : id;
        int a = 0, b = 0;
        switch (action) {
            case AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS:
                if (node == NONE) {
                    break;
                }
                if (node == at) {
                    return false;
                }
                int old = at;
                go(node);
                if (old != NONE) { // first: ViewRootImpl takes it as the end of any focus
                    send(old, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED);
                }
                send(node, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED);
                return true;
            case AccessibilityNodeInfo.ACTION_CLEAR_ACCESSIBILITY_FOCUS:
                if (node == NONE) {
                    break;
                }
                if (node != at) {
                    return false;
                }
                go(NONE);
                send(node, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED);
                return true;
            case AccessibilityNodeInfo.ACTION_SET_SELECTION:
                if (args != null) {
                    a = args.getInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, 0);
                    b = args.getInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, a);
                }
                break;
            case AccessibilityNodeInfo.ACTION_SET_TEXT:
                CharSequence s = args == null ? null
                        : args.getCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE);
                if (s != null) {
                    Shim.send(s, 0, s.length());
                }
                break;
            case AccessibilityNodeInfo.ACTION_NEXT_AT_MOVEMENT_GRANULARITY:
            case AccessibilityNodeInfo.ACTION_PREVIOUS_AT_MOVEMENT_GRANULARITY:
                if (args != null) {
                    a = args.getInt(AccessibilityNodeInfo.ACTION_ARGUMENT_MOVEMENT_GRANULARITY_INT);
                    b = args.getBoolean(AccessibilityNodeInfo.ACTION_ARGUMENT_EXTEND_SELECTION_BOOLEAN) ? 1 : 0;
                }
                break;
            case android.R.id.accessibilityActionSetProgress:
                if (args == null) {
                    return false;
                }
                a = Float.floatToRawIntBits(args.getFloat(AccessibilityNodeInfo.ACTION_ARGUMENT_PROGRESS_VALUE));
                break;
            default:
        }
        if (Shim.accessDo(node, action, a, b) != 0) {
            if (action == AccessibilityNodeInfo.ACTION_CLICK) {
                send(node, AccessibilityEvent.TYPE_VIEW_CLICKED);
            }
            return true;
        }
        return node == NONE && view.performAccessibilityAction(action, args);
    }

    private void go(int id) {
        at = id;
        Shim.accessAt(id);
        view.invalidate();
    }

    /** What Go has to tell. */
    void events() {
        while (read(Shim.accessEvent())) {
            int kind = num(), id = num();
            switch (kind) {
                case CHANGED:
                    if (!changed) {
                        changed = true;
                        view.postDelayed(this::tellChanged, Math.max(0, told + REST_MS - SystemClock.uptimeMillis()));
                    }
                    break;
                case GONE:
                    if (at != NONE) {
                        int old = at;
                        go(NONE);
                        send(old, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED);
                    }
                    break;
                case SCREEN: {
                    AccessibilityEvent e = event(id, AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED);
                    e.setContentChangeTypes(id == NONE ? AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_DISAPPEARED
                            : AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_APPEARED);
                    String title = text();
                    if (!title.isEmpty()) {
                        e.getText().add(title);
                    }
                    send(e);
                    break;
                }
                case FOCUS:
                    send(id, AccessibilityEvent.TYPE_VIEW_FOCUSED);
                    break;
                case SCROLL: {
                    AccessibilityEvent e = event(id, AccessibilityEvent.TYPE_VIEW_SCROLLED);
                    e.setScrollable(true);
                    e.setScrollX(num());
                    e.setScrollY(num());
                    e.setMaxScrollX(num());
                    e.setMaxScrollY(num());
                    e.setScrollDeltaX(num());
                    e.setScrollDeltaY(num());
                    send(e);
                    break;
                }
                case TEXT: {
                    AccessibilityEvent e = event(id, AccessibilityEvent.TYPE_VIEW_TEXT_CHANGED);
                    e.setFromIndex(num());
                    e.setRemovedCount(num());
                    e.setAddedCount(num());
                    e.setBeforeText(text());
                    e.getText().add(text());
                    send(e);
                    break;
                }
                case SELECT: {
                    AccessibilityEvent e = event(id, AccessibilityEvent.TYPE_VIEW_TEXT_SELECTION_CHANGED);
                    e.setFromIndex(num());
                    e.setToIndex(num());
                    String s = text();
                    e.setItemCount(s.length());
                    e.getText().add(s);
                    send(e);
                    break;
                }
                case MOVE: {
                    AccessibilityEvent e = event(id,
                            AccessibilityEvent.TYPE_VIEW_TEXT_TRAVERSED_AT_MOVEMENT_GRANULARITY);
                    e.setAction(num());
                    e.setMovementGranularity(num());
                    e.setFromIndex(num());
                    e.setToIndex(num());
                    e.getText().add(text());
                    send(e);
                    break;
                }
                case SAY: {
                    if (num() != 0 && manager.isEnabled()) {
                        manager.interrupt(); // what it is saying
                    }
                    AccessibilityEvent e = event(NONE, AccessibilityEvent.TYPE_ANNOUNCEMENT);
                    e.getText().add(text());
                    send(e);
                    break;
                }
                case STATE: {
                    AccessibilityEvent e = event(id, AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
                    e.setContentChangeTypes(num());
                    send(e);
                    break;
                }
                default:
            }
        }
    }

    private void tellChanged() {
        changed = false;
        told = SystemClock.uptimeMillis();
        AccessibilityEvent e = event(NONE, AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
        e.setContentChangeTypes(AccessibilityEvent.CONTENT_CHANGE_TYPE_SUBTREE);
        send(e);
    }

    private AccessibilityEvent event(int id, int type) {
        AccessibilityEvent e = new AccessibilityEvent(type);
        Context c = view.getContext();
        e.setPackageName(c.getPackageName());
        e.setClassName("android.view.View");
        e.setEnabled(true);
        if (id == NONE) {
            e.setSource(view);
        } else {
            e.setSource(view, id);
        }
        return e;
    }

    private void send(int id, int type) {
        send(event(id, type));
    }

    private void send(AccessibilityEvent e) {
        if (manager.isEnabled() && view.getParent() != null) {
            view.getParent().requestSendAccessibilityEvent(view, e);
        }
    }

    /** The finger that explores: TalkBack reads what it enters. */
    boolean hover(MotionEvent e) {
        if (!manager.isTouchExplorationEnabled()) {
            return false;
        }
        int id = e.getActionMasked() == MotionEvent.ACTION_HOVER_EXIT ? NONE : Shim.accessHit(e.getX(), e.getY());
        if (id != hovered) {
            int old = hovered;
            hovered = id;
            if (id != NONE) {
                send(id, AccessibilityEvent.TYPE_VIEW_HOVER_ENTER);
            }
            if (old != NONE) {
                send(old, AccessibilityEvent.TYPE_VIEW_HOVER_EXIT);
            }
        }
        return true;
    }
}
