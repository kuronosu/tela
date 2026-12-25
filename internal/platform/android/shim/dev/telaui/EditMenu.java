package dev.telaui;

import android.graphics.Rect;
import android.view.ActionMode;
import android.view.Menu;
import android.view.MenuItem;
import android.view.View;

/** The system's floating toolbar for a selection that Go draws (editmenu_android.go). */
final class EditMenu extends ActionMode.Callback2 {
    // platform.EditItems, with the system's items in its order.
    private static final int[][] ITEMS = {
        {1, android.R.id.cut, android.R.string.cut},
        {2, android.R.id.copy, android.R.string.copy},
        {4, android.R.id.paste, android.R.string.paste},
        {8, android.R.id.selectAll, android.R.string.selectAll},
    };

    private final View view;
    private final Rect area = new Rect();
    private ActionMode mode; // null while none shows
    private int items;

    EditMenu(View view) {
        this.view = view;
    }

    /** Shows the menu that Go has now, moves it or hides it. */
    void update() {
        int had = items;
        items = Shim.menu(0);
        area.set(Shim.menu(1), Shim.menu(2), Shim.menu(3), Shim.menu(4));
        if (items == 0) {
            if (mode != null) {
                ActionMode old = mode;
                mode = null;
                old.finish();
            }
        } else if (mode == null) {
            mode = view.startActionMode(this, ActionMode.TYPE_FLOATING);
            if (mode == null) {
                Shim.menuChosen(0);
            }
        } else {
            if (had != items) {
                mode.invalidate();
            }
            mode.invalidateContentRect();
        }
    }

    @Override
    public boolean onCreateActionMode(ActionMode m, Menu menu) {
        return true; // onPrepareActionMode follows
    }

    @Override
    public boolean onPrepareActionMode(ActionMode m, Menu menu) {
        menu.clear();
        for (int[] i : ITEMS) {
            if ((items & i[0]) != 0) {
                menu.add(Menu.NONE, i[1], Menu.NONE, i[2]).setShowAsAction(MenuItem.SHOW_AS_ACTION_ALWAYS);
            }
        }
        return true;
    }

    @Override
    public boolean onActionItemClicked(ActionMode m, MenuItem item) {
        for (int[] i : ITEMS) {
            if (i[1] == item.getItemId()) {
                Shim.menuChosen(i[0]); // Go hides the menu, or keeps it
                return true;
            }
        }
        return false;
    }

    @Override
    public void onDestroyActionMode(ActionMode m) {
        if (mode == m) {
            mode = null;
            Shim.menuChosen(0);
        }
    }

    @Override
    public void onGetContentRect(ActionMode m, View v, Rect out) {
        out.set(area);
    }
}
