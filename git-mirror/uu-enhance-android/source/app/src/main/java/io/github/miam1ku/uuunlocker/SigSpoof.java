package io.github.miam1ku.uuunlocker;

import android.content.pm.PackageInfo;
import android.content.pm.Signature;
import android.util.Base64;

import org.json.JSONObject;

import java.io.InputStream;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;

import io.github.libxposed.api.XposedInterface;
import io.github.libxposed.api.XposedModule;

/**
 * 签名伪装兜底。
 *
 * 应用（UU远程 4.50.0 的 Ba.p / case 6）会：
 *   1. 取服务器下发的 apk_signatures 列表；
 *   2. 用 PackageManager.getPackageInfo(pkg, GET_SIGNING_CERTIFICATES) 拿本机签名；
 *   3. 逐个算 SHA-256 十六进制摘要比对，全不匹配就弹「当前客户端非官方版本」并跳官网。
 *
 * LSPatch 打独立版时用 -l 2 会在 PackageManager 层把签名换回官方签名，这是首选修复。
 * 这里再做一层：独立版的 assets/lspatch/config.json 里有 originalSignature（原始签名 DER 的 base64），
 * 模块把它读出来，hook PackageManager.getPackageInfo 的所有重载，把返回值里的签名替换掉。
 *
 * 模块版（LSPosed）下签名本来就是官方的、config.json 也不存在，本类会直接跳过，不会产生副作用。
 */
final class SigSpoof {

    private static final String CONFIG_ENTRY = "assets/lspatch/config.json";
    private static final String PM_CLASS = "android.app.ApplicationPackageManager";

    private static Signature sOriginal;
    private static String sOwnPackage;
    private static boolean sDone;

    private SigSpoof() {
    }

    static void install(XposedModule mod, ClassLoader cl, String apkPath, String packageName) {
        if (sDone) {
            return;
        }
        sDone = true;
        try {
            sOwnPackage = packageName;
            sOriginal = loadOriginal(apkPath);
            if (sOriginal == null) {
                Xlog.i("没有 lspatch config.json（LSPosed 模式），签名伪装跳过");
                return;
            }
            Xlog.i("已取得官方签名，安装 PackageManager 签名伪装");

            Class<?> pm = Class.forName(PM_CLASS);
            int count = 0;
            for (Method m : pm.getDeclaredMethods()) {
                if (!"getPackageInfo".equals(m.getName())) {
                    continue;
                }
                if (hookOne(mod, m)) {
                    count++;
                }
            }
            Xlog.i("签名伪装 hook 数=" + count);
        } catch (Throwable t) {
            Xlog.e("签名伪装安装失败", t);
        }
    }

    private static boolean hookOne(XposedModule mod, Method m) {
        try {
            mod.hook(m)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .intercept(chain -> {
                        Object result = chain.proceed();
                        if (result instanceof PackageInfo) {
                            spoof((PackageInfo) result);
                        }
                        return result;
                    });
            return true;
        } catch (Throwable t) {
            Xlog.e("hook getPackageInfo 失败 " + m, t);
            return false;
        }
    }

    private static void spoof(PackageInfo pi) {
        if (pi == null || sOriginal == null) {
            return;
        }
        // 只改自己，别动别的包
        if (sOwnPackage != null && pi.packageName != null && !sOwnPackage.equals(pi.packageName)) {
            return;
        }
        try {
            if (pi.signatures != null) {
                for (int i = 0; i < pi.signatures.length; i++) {
                    pi.signatures[i] = sOriginal;
                }
            }
            if (pi.signingInfo != null) {
                Signature[] signers = pi.signingInfo.getApkContentsSigners();
                if (signers != null) {
                    for (int i = 0; i < signers.length; i++) {
                        signers[i] = sOriginal;
                    }
                }
                replaceSigningDetails(pi.signingInfo, sOriginal);
            }
        } catch (Throwable t) {
            Xlog.e("替换签名失败", t);
        }
    }

    /** SigningInfo 内部是 SigningDetails，字段名在 Android 13 前后不同，两个都试。 */
    private static void replaceSigningDetails(Object signingInfo, Signature original) {
        try {
            Field f = signingInfo.getClass().getDeclaredField("mSigningDetails");
            f.setAccessible(true);
            Object details = f.get(signingInfo);
            if (details == null) {
                return;
            }
            for (String name : new String[]{"mSignatures", "signatures"}) {
                try {
                    Field sf = details.getClass().getDeclaredField(name);
                    sf.setAccessible(true);
                    Object cur = sf.get(details);
                    if (cur instanceof Signature[]) {
                        int len = Math.max(((Signature[]) cur).length, 1);
                        Signature[] replaced = new Signature[len];
                        for (int i = 0; i < len; i++) {
                            replaced[i] = original;
                        }
                        sf.set(details, replaced);
                        return;
                    }
                } catch (Throwable ignored) {
                }
            }
        } catch (Throwable ignored) {
        }
    }

    /**
     * 从 APK 里读 assets/lspatch/config.json 的 originalSignature。
     * 走 ZipFile 而不是 Context.getAssets()：应用自己的 assets 里也可能有同名路径，直接读 APK 更稳。
     */
    private static Signature loadOriginal(String apk) {
        if (apk == null) {
            return null;
        }
        ZipFile zf = null;
        try {
            zf = new ZipFile(apk);
            ZipEntry e = zf.getEntry(CONFIG_ENTRY);
            if (e == null) {
                return null;
            }
            InputStream in = zf.getInputStream(e);
            byte[] buf = new byte[Math.max((int) e.getSize(), 4096)];
            int off = 0;
            int r;
            while (off < buf.length && (r = in.read(buf, off, buf.length - off)) > 0) {
                off += r;
            }
            in.close();
            String json = new String(buf, 0, off, "UTF-8");
            String b64 = new JSONObject(json).optString("originalSignature", "");
            if (b64.length() == 0) {
                return null;
            }
            byte[] der = Base64.decode(b64, Base64.DEFAULT);
            return new Signature(der);
        } catch (Throwable t) {
            Xlog.e("读 lspatch config 失败", t);
            return null;
        } finally {
            if (zf != null) {
                try {
                    zf.close();
                } catch (Throwable ignored) {
                }
            }
        }
    }
}
