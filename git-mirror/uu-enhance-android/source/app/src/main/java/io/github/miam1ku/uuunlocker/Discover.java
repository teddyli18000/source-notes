package io.github.miam1ku.uuunlocker;

import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * 结构特征扫描器：不认识任何混淆名，只认「形状」。
 *
 * 判定用的都是语义稳定的特征：
 *   1. 授权枚举     = 枚举，常量含 FREE / MEMBERSHIP / LIMITED_FREE（枚举常量名被 Enum.name() 依赖，R8 不会改）
 *   2. 权益项枚举   = 枚举，常量含 screen_quality / screen_refresh_rate ...（同上）
 *   3. 权益抽象基类 = 抽象类，有一个 (long)->boolean 的实方法，且有一个返回授权枚举的抽象无参方法
 *   4. 会员等级枚举 = 枚举，常量含 NONE / PERSONAL_VIP / GLOBAL_VIP
 *   5. 会员状态枚举 = 3 个常量 AVAILABLE / ACTIVE / ENDED
 *   6. Userinfo     = 某个「静态 (Userinfo) -> 会员等级枚举」函数的入参类型
 *   7. 查询汇聚点   = 静态方法，参数里出现 (权益项枚举, long) 相邻组合，返回权益基类或集合
 *   8. 解锁判定     = 静态方法，(权益基类) -> boolean
 *   9. 推送分发器   = 方法，唯一入参是 com.remote.streamer.push.PushMsg（该包被 R8 keep，名字稳定）
 */
final class Discover {

    /** 明显不是业务代码的包，跳过以节省首启扫描时间；扫描失败会自动退回全量扫描。 */
    private static final String[] SKIP = {
            "android.", "androidx.", "java.", "javax.", "dalvik.", "sun.", "j$.", "libcore.",
            "kotlin.", "kotlinx.", "org.jetbrains.", "org.intellij.", "org.jetbrains.kotlin.",
            "com.google.", "com.squareup.", "okhttp3.", "retrofit2.", "io.reactivex.",
            "io.sentry.", "com.facebook.", "com.bytedance.", "com.tencent.", "com.alibaba.",
            "com.umeng.", "com.igexin.", "com.xiaomi.", "com.huawei.", "com.meizu.", "com.oppo.",
            "com.vivo.", "com.hihonor.", "com.asus.", "com.heytap.", "com.coloros.",
            "com.bumptech.", "coil.", "org.bouncycastle.", "com.caverock.", "org.json."
    };

    private static final String PUSH_MSG = "com.remote.streamer.push.PushMsg";

    private Discover() {
    }

    static Roles scan(ClassLoader cl, List<String> classNames) {
        Roles r = scanOnce(cl, classNames, true);
        if (r == null) {
            Xlog.i("第一轮（跳过第三方包）未命中，退回全量扫描");
            r = scanOnce(cl, classNames, false);
        }
        return r;
    }

    private static Roles scanOnce(ClassLoader cl, List<String> classNames, boolean useSkip) {
        long t0 = System.currentTimeMillis();

        List<Class<?>> classes = new ArrayList<>(4096);
        List<Method[]> declared = new ArrayList<>(4096);
        List<Class<?>> enums = new ArrayList<>(64);

        for (String n : classNames) {
            if (useSkip && skip(n)) {
                continue;
            }
            Class<?> c = Refl.load(n, cl);
            if (c == null) {
                continue;
            }
            if (isEnumLike(c)) {
                enums.add(c);
            } else if (!c.isInterface()) {
                classes.add(c);
                declared.add(Refl.methods(c));
            }
        }
        Xlog.i("扫描类 " + classNames.size() + "（加载 " + (classes.size() + enums.size())
                + "，耗时 " + (System.currentTimeMillis() - t0) + "ms）");

        Class<?> grant = null;
        Class<?> key = null;
        Class<?> level = null;
        Class<?> state = null;
        for (Class<?> e : enums) {
            Set<String> nm = enumNames(e);
            if (grant == null && nm.contains("MEMBERSHIP") && nm.contains("FREE")) {
                grant = e;
            }
            if (key == null && nm.contains("screen_quality")) {
                key = e;
            }
            if (level == null && nm.contains("GLOBAL_VIP") && nm.contains("PERSONAL_VIP")) {
                level = e;
            }
            if (state == null && nm.size() == 3 && nm.contains("AVAILABLE") && nm.contains("ACTIVE")
                    && nm.contains("ENDED")) {
                state = e;
            }
        }
        if (grant == null || key == null || level == null) {
            Xlog.i("枚举角色缺失 grant=" + grant + " key=" + key + " level=" + level);
            return null;
        }
        Xlog.i("枚举命中 grant=" + grant.getName() + " key=" + key.getName()
                + " level=" + level.getName() + " state=" + (state == null ? "-" : state.getName()));

        Class<?> base = findBase(classes, declared, grant);
        if (base == null) {
            Xlog.i("未找到权益抽象基类");
            return null;
        }
        Xlog.i("权益基类 " + base.getName());

        Class<?> pushMsg = Refl.load(PUSH_MSG, cl);

        Class<?> mapper = null;
        Class<?> agg = null;
        Class<?> check = null;
        Class<?> mfns = null;
        Class<?> user = null;
        Set<String> pushClasses = new LinkedHashSet<>();
        Class<?> ui = null;

        for (int i = 0; i < classes.size(); i++) {
            Class<?> c = classes.get(i);
            for (Method m : declared.get(i)) {
                int mod = m.getModifiers();
                boolean st = Modifier.isStatic(mod);
                if (Modifier.isAbstract(mod)) {
                    continue;
                }
                Class<?> ret = m.getReturnType();
                Class<?>[] p = m.getParameterTypes();

                if (st && p.length == 1 && p[0] == key && ret == base && mapper == null) {
                    mapper = c;
                }
                if (st && p.length >= 2 && (ret == base || java.util.Collection.class.isAssignableFrom(ret))) {
                    for (int j = 0; j + 1 < p.length; j++) {
                        if (p[j] == key && p[j + 1] == long.class) {
                            agg = c;
                            break;
                        }
                    }
                }
                if (st && p.length == 1 && p[0] == base && ret == boolean.class && check == null) {
                    check = c;
                }
                if (st && p.length == 1 && ret == level && mfns == null) {
                    mfns = c;
                    user = p[0];
                }
                if (pushMsg != null && p.length == 1 && p[0] == pushMsg) {
                    pushClasses.add(c.getName());
                }
                if (st && p.length >= 1 && p[0] == level && ret == void.class && ui == null) {
                    ui = c;
                }
            }
        }

        Roles roles = new Roles();
        roles.put(Roles.GRANT, grant.getName());
        roles.put(Roles.KEY, key.getName());
        roles.put(Roles.BASE, base.getName());
        roles.put(Roles.LEVEL, level.getName());
        roles.put(Roles.STATE, state == null ? null : state.getName());
        roles.put(Roles.MAPPER, mapper == null ? null : mapper.getName());
        roles.put(Roles.AGG, agg == null ? null : agg.getName());
        roles.put(Roles.CHECK, check == null ? null : check.getName());
        roles.put(Roles.MFNS, mfns == null ? null : mfns.getName());
        roles.put(Roles.USER, user == null ? null : user.getName());
        roles.put(Roles.PUSH, pushClasses.isEmpty() ? null : String.join(",", pushClasses));
        roles.put(Roles.UI, ui == null ? null : ui.getName());

        Xlog.i("角色解析 " + roles);
        if (!roles.has(Roles.GRANT, Roles.KEY, Roles.BASE, Roles.MAPPER, Roles.AGG, Roles.USER)) {
            return null;
        }
        return roles;
    }

    /** 权益基类：抽象、有 (long)->boolean 的实方法、有返回授权枚举的抽象无参方法。 */
    private static Class<?> findBase(List<Class<?>> classes, List<Method[]> declared, Class<?> grant) {
        Class<?> best = null;
        int bestScore = -1;
        for (int i = 0; i < classes.size(); i++) {
            Class<?> c = classes.get(i);
            if (!Modifier.isAbstract(c.getModifiers()) || c.isInterface() || c.isEnum()) {
                continue;
            }
            boolean validity = false;
            boolean grantAccessor = false;
            int abstractNoArg = 0;
            int longAccessors = 0;
            for (Method m : declared.get(i)) {
                int mod = m.getModifiers();
                Class<?>[] p = m.getParameterTypes();
                Class<?> ret = m.getReturnType();
                if (!Modifier.isStatic(mod) && !Modifier.isAbstract(mod)
                        && p.length == 1 && p[0] == long.class && ret == boolean.class) {
                    validity = true;
                }
                if (!Modifier.isStatic(mod) && Modifier.isAbstract(mod) && p.length == 0) {
                    abstractNoArg++;
                    if (ret == grant) {
                        grantAccessor = true;
                    }
                    if (ret == Long.class) {
                        longAccessors++;
                    }
                }
            }
            if (!validity || !grantAccessor) {
                continue;
            }
            int score = abstractNoArg * 10 + longAccessors;
            if (score > bestScore) {
                bestScore = score;
                best = c;
            }
        }
        return best;
    }

    /** 枚举判定：优先 ACC_ENUM，其次「有 static values() 返回自身数组」。 */
    static boolean isEnumLike(Class<?> c) {
        try {
            if (c.isEnum()) {
                return true;
            }
            Method m = c.getDeclaredMethod("values");
            return Modifier.isStatic(m.getModifiers())
                    && m.getReturnType().isArray()
                    && m.getReturnType().getComponentType() == c;
        } catch (Throwable t) {
            return false;
        }
    }

    static Set<String> enumNames(Class<?> e) {
        Set<String> out = new LinkedHashSet<>();
        for (Object o : Enums.constants(e)) {
            String n = Enums.name(o);
            if (n != null) {
                out.add(n);
            }
        }
        return out;
    }

    private static boolean skip(String n) {
        for (String p : SKIP) {
            if (n.startsWith(p)) {
                return true;
            }
        }
        return false;
    }

    static Set<String> asSet(String... s) {
        return new HashSet<>(Arrays.asList(s));
    }
}
