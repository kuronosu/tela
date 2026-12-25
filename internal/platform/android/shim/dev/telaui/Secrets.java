package dev.telaui;

import android.os.Handler;
import android.os.Looper;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import java.security.GeneralSecurityException;
import java.security.Key;
import java.security.KeyStore;
import java.util.Arrays;
import java.util.Base64;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import javax.crypto.AEADBadTagException;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.spec.GCMParameterSpec;

/**
 * Enciphers what Go keeps in its files (secret_android.go) with a key of the
 * system's keystore, which leaves it for nobody. What comes out is the nonce, 12
 * bytes that the keystore chooses, and the text with its tag.
 */
final class Secrets {
    static final int DONE = 0, LOST = 1, FAILED = 2;

    private static final String KEY = "dev.telaui.secrets";
    private static final int NONCE = 12;
    private static final ExecutorService worker = Executors.newSingleThreadExecutor();

    private Secrets() {}

    static void run(boolean seal, int id, String about, String data) {
        worker.execute(() -> {
            int how = DONE;
            String text;
            try {
                byte[] a = Base64.getDecoder().decode(about), d = Base64.getDecoder().decode(data);
                byte[] out = seal ? seal(a, d) : unseal(a, d);
                how = out == null ? LOST : DONE;
                text = out == null ? "" : Base64.getEncoder().encodeToString(out);
            } catch (AEADBadTagException | KeyPermanentlyInvalidatedException e) {
                how = LOST;
                text = "";
            } catch (Exception e) {
                how = FAILED;
                text = e.toString();
            }
            int h = how;
            String t = text;
            new Handler(Looper.getMainLooper()).post(() -> {
                Shim.send(t, 0, t.length());
                Shim.ciphered(id, h);
            });
        });
    }

    private static byte[] seal(byte[] about, byte[] data) throws Exception {
        Key k = key();
        if (k == null) {
            KeyGenerator g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
            g.init(new KeyGenParameterSpec.Builder(KEY, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).build());
            k = g.generateKey();
        }
        Cipher c = cipher();
        c.init(Cipher.ENCRYPT_MODE, k);
        c.updateAAD(about);
        byte[] text = c.doFinal(data), nonce = c.getIV();
        if (nonce.length != NONCE) {
            throw new GeneralSecurityException("a nonce of " + nonce.length + " bytes");
        }
        byte[] out = Arrays.copyOf(nonce, NONCE + text.length);
        System.arraycopy(text, 0, out, NONCE, text.length);
        return out;
    }

    /** null when there is no key. */
    private static byte[] unseal(byte[] about, byte[] data) throws Exception {
        Key k = key();
        if (k == null || data.length < NONCE) {
            return null;
        }
        Cipher c = cipher();
        c.init(Cipher.DECRYPT_MODE, k, new GCMParameterSpec(128, data, 0, NONCE));
        c.updateAAD(about);
        return c.doFinal(data, NONCE, data.length - NONCE);
    }

    private static Cipher cipher() throws GeneralSecurityException {
        return Cipher.getInstance("AES/GCM/NoPadding");
    }

    private static Key key() throws Exception {
        KeyStore s = KeyStore.getInstance("AndroidKeyStore");
        s.load(null);
        return s.getKey(KEY, null);
    }
}
