package dev.telaui;

import android.icu.text.BreakIterator;
import android.text.Editable;
import android.text.InputType;
import android.text.Selection;
import android.text.SpannableStringBuilder;
import android.text.TextUtils;
import android.view.KeyEvent;
import android.view.View;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.ExtractedText;
import android.view.inputmethod.ExtractedTextRequest;
import android.view.inputmethod.InputConnection;
import android.view.inputmethod.InputMethodManager;

/**
 * A copy of the app's text field, which the keyboard reads and edits without
 * waiting for Go. BaseInputConnection knows what each request of a keyboard
 * does to an Editable; what comes out goes to Go (textsync.go has the rest).
 */
final class TextField {
    private final View view;
    private final SpannableStringBuilder text = new SpannableStringBuilder();
    private Keys keys;
    private ExtractedTextRequest watched; // the keyboard wants to know of changes

    // What Go and the system know of the text.
    private String told = "";
    private int anchor, cursor, markStart = -1, markEnd = -1;
    private int edits; // the number of the last edit
    private int taken; // of the last update taken

    TextField(View v) {
        view = v;
        Selection.setSelection(text, 0);
    }

    private InputMethodManager manager() {
        return view.getContext().getSystemService(InputMethodManager.class);
    }

    /** Sends Go and the system what changed. */
    private void changed() {
        String now = text.toString();
        int a = Math.max(0, Selection.getSelectionStart(text)), c = Math.max(0, Selection.getSelectionEnd(text));
        int from = BaseInputConnection.getComposingSpanStart(text), to = BaseInputConnection.getComposingSpanEnd(text);
        if (from > to) {
            int f = from;
            from = to;
            to = f;
        }
        if (from == to) {
            from = to = -1;
        }
        if (a == anchor && c == cursor && from == markStart && to == markEnd && now.equals(told)) {
            return;
        }
        int head = 0, tail = 0, both = Math.min(now.length(), told.length());
        while (head < both && now.charAt(head) == told.charAt(head)) {
            head++;
        }
        while (tail < both - head && now.charAt(now.length() - 1 - tail) == told.charAt(told.length() - 1 - tail)) {
            tail++;
        }
        remember(now, a, c, from, to);
        Shim.send(now, head, now.length() - tail);
        Shim.edit(++edits, taken, head, tail, a, c, from, to);
        tellKeyboard();
    }

    private void remember(String now, int a, int c, int from, int to) {
        told = now;
        anchor = a;
        cursor = c;
        markStart = from;
        markEnd = to;
    }

    private void tellKeyboard() {
        manager().updateSelection(view, Math.min(anchor, cursor), Math.max(anchor, cursor), markStart, markEnd);
        if (watched != null) {
            manager().updateExtractedText(view, watched.token, extract());
        }
    }

    private ExtractedText extract() {
        ExtractedText t = new ExtractedText();
        t.text = told;
        t.partialStartOffset = t.partialEndOffset = -1;
        t.selectionStart = Math.min(anchor, cursor);
        t.selectionEnd = Math.max(anchor, cursor);
        t.flags = (Shim.field() & 256) == 0 ? ExtractedText.FLAG_SINGLE_LINE : 0;
        return t;
    }

    /** Takes the field of the app, when it is not what the keyboard has. */
    void update() {
        int id = Shim.take(edits);
        if (id == 0) {
            return;
        }
        String now = Shim.receive(Shim.update(Shim.UPDATE_LENGTH));
        int a = Shim.update(Shim.UPDATE_ANCHOR), c = Shim.update(Shim.UPDATE_CURSOR);
        int from = Shim.update(Shim.UPDATE_MARK_START), to = Shim.update(Shim.UPDATE_MARK_END);
        if (from == to) {
            from = to = -1;
        }
        // A keyboard takes a new selection as the user's. It does not look for
        // another text, nor for a composition that is gone: then it starts
        // over, which costs the page of symbols it may be on.
        boolean restart = Shim.update(Shim.UPDATE_RESTART) != 0
                || markStart != markEnd && (from != markStart || to != markEnd)
                || !now.equals(told) && a == anchor && c == cursor;
        taken = id;
        BaseInputConnection.removeComposingSpans(text);
        text.replace(0, text.length(), now);
        Selection.setSelection(text, a, c);
        if (from >= 0 && !restart && keys != null) {
            keys.batch++; // not an edit
            keys.setComposingRegion(from, to);
            keys.batch--;
        }
        remember(now, a, c, restart ? -1 : from, restart ? -1 : to);
        if (restart) {
            // It does nothing while the view is not the one the system types
            // in; then the connection there is goes on with the new text.
            manager().restartInput(view);
        } else {
            tellKeyboard();
        }
    }

    /**
     * Ends the composition as it is, before a key: the app takes one during a
     * composition for the keyboard's. The edits go first, also those of a
     * batch that is still open. The keyboard starts over, or its next letter
     * would bring the word again.
     */
    void finish() {
        BaseInputConnection.removeComposingSpans(text);
        boolean composing = markStart != markEnd;
        changed();
        if (composing) {
            manager().restartInput(view);
        }
    }

    InputConnection connect(EditorInfo out) {
        int field = Shim.field();
        if (field < 0) {
            return null;
        }
        // The system may ask twice and type in the first: all of them edit the
        // same text.
        keys = new Keys();
        watched = null;
        keys.finishComposingText(); // of the connection before
        boolean lines = (field & 256) != 0;
        int purpose = field & 255;
        out.inputType = inputType(purpose) | (lines ? InputType.TYPE_TEXT_FLAG_MULTI_LINE : 0);
        out.imeOptions = EditorInfo.IME_FLAG_NO_FULLSCREEN | EditorInfo.IME_FLAG_NO_EXTRACT_UI;
        if (purpose == PASSWORD) {
            out.imeOptions |= EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING;
        }
        if (lines) {
            out.imeOptions |= EditorInfo.IME_FLAG_NO_ENTER_ACTION;
        } else {
            out.imeOptions |= purpose == SEARCH ? EditorInfo.IME_ACTION_SEARCH : EditorInfo.IME_ACTION_DONE;
        }
        out.initialSelStart = Math.min(anchor, cursor);
        out.initialSelEnd = Math.max(anchor, cursor);
        out.initialCapsMode = TextUtils.getCapsMode(text, out.initialSelStart, out.inputType);
        out.setInitialSurroundingText(told);
        return keys;
    }

    // Two of platform.TextPurpose.
    private static final int PASSWORD = 1, SEARCH = 6;

    /** The input type of a platform.TextPurpose. */
    private static int inputType(int purpose) {
        switch (purpose) {
            case PASSWORD:
                return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD;
            case 2:
                return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS;
            case 3:
                return InputType.TYPE_CLASS_NUMBER | InputType.TYPE_NUMBER_FLAG_SIGNED | InputType.TYPE_NUMBER_FLAG_DECIMAL;
            case 4:
                return InputType.TYPE_CLASS_PHONE;
            case 5:
                return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI;
            case SEARCH:
                return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_AUTO_CORRECT;
            default:
                return InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_AUTO_CORRECT
                        | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES;
        }
    }

    /** The keyboard's edits. */
    private final class Keys extends BaseInputConnection {
        int batch;

        Keys() {
            super(view, true);
        }

        @Override
        public Editable getEditable() {
            return text;
        }

        @Override
        public boolean beginBatchEdit() {
            batch++;
            return true;
        }

        @Override
        public boolean endBatchEdit() {
            if (batch == 0) {
                return false;
            }
            if (--batch == 0) {
                changed();
            }
            return batch > 0;
        }

        @Override
        public boolean setSelection(int start, int end) {
            beginBatchEdit();
            boolean ok = super.setSelection(start, end);
            endBatchEdit();
            return ok;
        }

        @Override
        public boolean commitText(CharSequence s, int at) {
            // In a field of several lines the keyboard wants to find the new
            // line at once; Go makes the key of it.
            return "\n".contentEquals(s) && (Shim.field() & 256) == 0
                    ? press(KeyEvent.KEYCODE_ENTER, 0, 0) : super.commitText(s, at);
        }

        @Override
        public boolean performEditorAction(int action) {
            return press(KeyEvent.KEYCODE_ENTER, 0, 0);
        }

        /** Types a key, which the app may want for something else than text. */
        private boolean press(int code, int character, int meta) {
            finish();
            Shim.key(code, character, 1, 0, meta);
            Shim.key(code, character, 0, 0, meta);
            return true;
        }

        private boolean atStart() {
            return Selection.getSelectionStart(text) <= 0 && Selection.getSelectionEnd(text) <= 0;
        }

        @Override
        public boolean deleteSurroundingText(int before, int after) {
            // Nothing to delete that the copy knows of: the app may have a
            // password there, or do something else with the key.
            if (before > 0 && after == 0 && atStart()) {
                return press(KeyEvent.KEYCODE_DEL, 0, 0);
            }
            return super.deleteSurroundingText(before, after);
        }

        @Override
        public boolean deleteSurroundingTextInCodePoints(int before, int after) {
            if (before > 0 && after == 0 && atStart()) {
                return press(KeyEvent.KEYCODE_DEL, 0, 0);
            }
            return super.deleteSurroundingTextInCodePoints(before, after);
        }

        @Override
        public boolean sendKeyEvent(KeyEvent e) {
            // Here and not as a key, so that a keyboard that deletes and goes
            // on reads the text without what it deleted.
            if (e.getKeyCode() == KeyEvent.KEYCODE_DEL && e.hasNoModifiers()) {
                return e.getAction() != KeyEvent.ACTION_DOWN || delete();
            }
            return view.dispatchKeyEvent(e);
        }

        private boolean delete() {
            if (atStart()) {
                return press(KeyEvent.KEYCODE_DEL, 0, 0);
            }
            int a = Selection.getSelectionStart(text), c = Selection.getSelectionEnd(text);
            int from = Math.min(a, c), to = Math.max(a, c);
            if (from == to) {
                BreakIterator characters = BreakIterator.getCharacterInstance();
                characters.setText(text.toString());
                from = characters.preceding(to);
            }
            beginBatchEdit();
            text.delete(from, to);
            endBatchEdit();
            return true;
        }

        @Override
        public boolean performContextMenuAction(int id) {
            int ctrl = KeyEvent.META_CTRL_ON | KeyEvent.META_CTRL_LEFT_ON;
            if (id == android.R.id.selectAll) {
                return press(KeyEvent.KEYCODE_A, 'a', ctrl);
            } else if (id == android.R.id.copy) {
                return press(KeyEvent.KEYCODE_C, 'c', ctrl);
            } else if (id == android.R.id.cut) {
                return press(KeyEvent.KEYCODE_X, 'x', ctrl);
            } else if (id == android.R.id.paste || id == android.R.id.pasteAsPlainText) {
                return press(KeyEvent.KEYCODE_V, 'v', ctrl);
            } else if (id == android.R.id.undo) {
                return press(KeyEvent.KEYCODE_Z, 'z', ctrl);
            } else if (id == android.R.id.redo) {
                return press(KeyEvent.KEYCODE_Y, 'y', ctrl);
            }
            return false;
        }

        @Override
        public ExtractedText getExtractedText(ExtractedTextRequest r, int flags) {
            if ((flags & GET_EXTRACTED_TEXT_MONITOR) != 0) {
                watched = r;
            }
            return extract();
        }
    }
}
