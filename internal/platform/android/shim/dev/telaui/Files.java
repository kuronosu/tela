package dev.telaui;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import android.webkit.MimeTypeMap;
import java.io.File;
import java.io.FileNotFoundException;
import java.util.Locale;

/**
 * Lets another app read a file that this one opens in it or shares. The address
 * has the path. It is not exported, so the system lets an app read only the
 * addresses that an Intent granted it.
 */
public final class Files extends ContentProvider {
    static Uri uri(Context c, String path) {
        return new Uri.Builder().scheme("content").authority(c.getPackageName() + ".telaui.files").path(path).build();
    }

    static String type(String path) {
        String name = path.substring(path.lastIndexOf('/') + 1);
        String type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(
                name.substring(name.lastIndexOf('.') + 1).toLowerCase(Locale.ROOT));
        return type == null ? "application/octet-stream" : type;
    }

    @Override
    public boolean onCreate() {
        return true;
    }

    @Override
    public String getType(Uri uri) {
        return type(uri.getPath());
    }

    @Override
    public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        if (!mode.equals("r")) {
            throw new SecurityException("only to read");
        }
        return ParcelFileDescriptor.open(new File(uri.getPath()), ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override
    public Cursor query(Uri uri, String[] columns, String selection, String[] args, String order) {
        if (columns == null) {
            columns = new String[] {OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
        }
        File f = new File(uri.getPath());
        MatrixCursor c = new MatrixCursor(columns, 1);
        MatrixCursor.RowBuilder row = c.newRow();
        for (String column : columns) {
            row.add(column.equals(OpenableColumns.DISPLAY_NAME) ? f.getName()
                    : column.equals(OpenableColumns.SIZE) ? (Object) f.length() : null);
        }
        return c;
    }

    @Override
    public Uri insert(Uri uri, ContentValues values) {
        throw new UnsupportedOperationException();
    }

    @Override
    public int update(Uri uri, ContentValues values, String selection, String[] args) {
        throw new UnsupportedOperationException();
    }

    @Override
    public int delete(Uri uri, String selection, String[] args) {
        throw new UnsupportedOperationException();
    }
}
