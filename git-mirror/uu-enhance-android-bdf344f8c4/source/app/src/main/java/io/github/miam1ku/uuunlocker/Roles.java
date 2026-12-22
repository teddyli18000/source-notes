package io.github.miam1ku.uuunlocker;

import java.util.LinkedHashMap;
import java.util.Map;

/**
 * 「角色 → 类名」映射。所有后续 hook 都只靠这份映射 + 结构特征定位方法，
 * 因此混淆名每版都会变，这份映射每版重算一次即可（同版本内缓存）。
 */
final class Roles {

    static final String GRANT = "grant";   // 权益授权枚举 FREE/MEMBERSHIP/LIMITED_FREE
    static final String KEY = "key";       // 权益项枚举 screen_quality ... viewing_mode
    static final String BASE = "base";     // 权益抽象基类
    static final String LEVEL = "level";   // 会员等级枚举 NONE/PERSONAL_VIP/GLOBAL_VIP
    static final String STATE = "state";   // 会员状态枚举 AVAILABLE/ACTIVE/ENDED
    static final String USER = "user";     // Userinfo 数据类
    static final String MFNS = "mfns";     // 会员相关的静态工具类（等级/状态/到期文案）
    static final String MAPPER = "mapper"; // 权益项 -> 默认权益实例 的映射函数所在类
    static final String AGG = "agg";       // 权益查询汇聚点（b0/k0/P）
    static final String CHECK = "check";   // 权益解锁判定（u(v) -> boolean）
    static final String PUSH = "push";     // 推送分发器（f(PushMsg)）
    static final String UI = "ui";         // 「我的」页会员横幅 Composable 所在文件类

    final Map<String, String> names = new LinkedHashMap<>();

    void put(String role, String className) {
        if (className != null) {
            names.put(role, className);
        }
    }

    String get(String role) {
        return names.get(role);
    }

    boolean has(String... required) {
        for (String r : required) {
            if (names.get(r) == null) {
                return false;
            }
        }
        return true;
    }

    String serialize(int versionCode) {
        StringBuilder sb = new StringBuilder("v=").append(versionCode);
        for (Map.Entry<String, String> e : names.entrySet()) {
            sb.append('|').append(e.getKey()).append('=').append(e.getValue());
        }
        return sb.toString();
    }

    static Roles parse(int versionCode, String raw) {
        if (raw == null) {
            return null;
        }
        Roles r = new Roles();
        int seenVersion = -1;
        for (String part : raw.split("\\|")) {
            int eq = part.indexOf('=');
            if (eq <= 0) {
                continue;
            }
            String k = part.substring(0, eq);
            String v = part.substring(eq + 1);
            if ("v".equals(k)) {
                try {
                    seenVersion = Integer.parseInt(v);
                } catch (Throwable ignored) {
                }
            } else {
                r.names.put(k, v);
            }
        }
        if (seenVersion != versionCode) {
            return null;
        }
        return r;
    }

    @Override
    public String toString() {
        return names.toString();
    }
}
