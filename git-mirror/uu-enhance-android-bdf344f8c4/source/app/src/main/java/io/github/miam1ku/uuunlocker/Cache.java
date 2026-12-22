package io.github.miam1ku.uuunlocker;

import android.content.Context;
import android.content.SharedPreferences;

/** 同版本内的角色映射缓存：让第二次启动免掉全量类扫描（首启约 1s，命中后 <50ms）。 */
final class Cache {

    private static final String SP = "yg_uu_unlock";
    private static final String K_ROLES = "roles";
    private static final String K_VERSION = "version_code";

    private Cache() {
    }

    static Roles load(Context ctx, int versionCode) {
        if (ctx == null || versionCode <= 0) {
            return null;
        }
        try {
            SharedPreferences sp = ctx.getSharedPreferences(SP, Context.MODE_PRIVATE);
            if (sp.getInt(K_VERSION, -1) != versionCode) {
                return null;
            }
            return Roles.parse(versionCode, sp.getString(K_ROLES, null));
        } catch (Throwable t) {
            Xlog.e("cache load failed", t);
            return null;
        }
    }

    static void save(Context ctx, int versionCode, Roles roles) {
        if (ctx == null || roles == null || versionCode <= 0) {
            return;
        }
        try {
            ctx.getSharedPreferences(SP, Context.MODE_PRIVATE).edit()
                    .putInt(K_VERSION, versionCode)
                    .putString(K_ROLES, roles.serialize(versionCode))
                    .apply();
        } catch (Throwable t) {
            Xlog.e("cache save failed", t);
        }
    }
}
