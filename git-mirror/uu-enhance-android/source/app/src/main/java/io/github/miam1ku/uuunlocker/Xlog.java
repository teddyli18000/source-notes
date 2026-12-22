package io.github.miam1ku.uuunlocker;

import android.util.Log;

import io.github.libxposed.api.XposedModule;

/** 统一日志（走 libxposed API 102 的 Xposed log）。 */
final class Xlog {

    static final String TAG = "UUUnlock";

    private static volatile XposedModule sMod;

    private Xlog() {
    }

    static void attach(XposedModule mod) {
        sMod = mod;
    }

    static void i(String msg) {
        try {
            XposedModule mod = sMod;
            if (mod != null) {
                mod.log(Log.INFO, TAG, msg);
            }
        } catch (Throwable ignored) {
        }
    }

    static void e(String msg, Throwable t) {
        try {
            XposedModule mod = sMod;
            if (mod != null) {
                mod.log(Log.ERROR, TAG, msg, t);
            }
        } catch (Throwable ignored) {
        }
    }
}
