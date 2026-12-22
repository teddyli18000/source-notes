package io.github.miam1ku.uuunlocker;

import java.lang.reflect.Constructor;
import java.lang.reflect.Method;

/**
 * 会员权益实例的「自造」逻辑。
 *
 * 不依赖任何字段名：用「构造器形状」+「类型」造实例，再造完自检
 * （validity(startTime,endTime) 必须为 true、grant 必须是 MEMBERSHIP）。
 * 若首尾两个 Long 参数顺序被未来版本对调，自检会失败并自动换序重试 —— 这就是抗更新的关键。
 */
final class Craft {

    static final long EXPIRE = 4102444799L;          // 2099-12-31 23:59:59 UTC
    static final long BITRATE = 200_000_000L;        // 200 Mbps

    private Craft() {
    }

    static Object build(World w, Object key, Class<?> cls) {
        Constructor<?> ctor = pickCtor(w, cls);
        if (ctor == null) {
            Xlog.i("权益类 " + cls.getName() + " 没找到 (Long,Long,grant,...) 构造器，跳过");
            return null;
        }
        Class<?>[] pt = ctor.getParameterTypes();
        String keyName = Enums.name(key);
        if (keyName == null) {
            keyName = "";
        }
        Object[] args = new Object[pt.length];
        args[0] = null;
        args[1] = Long.valueOf(EXPIRE);
        args[2] = w.grantMember;
        for (int i = 3; i < pt.length; i++) {
            args[i] = valueFor(pt[i], keyName);
        }

        Object inst = Refl.construct(ctor, args);
        if (inst != null && valid(w, inst) && grantIsMember(w, inst)) {
            return inst;
        }

        // 兜底：start / end 顺序可能被对调
        Object tmp = args[0];
        args[0] = args[1];
        args[1] = tmp;
        Object swapped = Refl.construct(ctor, args);
        if (swapped != null && valid(w, swapped) && grantIsMember(w, swapped)) {
            Xlog.i("权益 " + cls.getSimpleName() + " 的 start/end 顺序与预期相反，已自适应");
            return swapped;
        }
        Xlog.i("权益 " + cls.getSimpleName() + " 自造失败，回退到「只改访问器」策略");
        return null;
    }

    private static Constructor<?> pickCtor(World w, Class<?> cls) {
        for (Constructor<?> c : Refl.ctors(cls)) {
            Class<?>[] p = c.getParameterTypes();
            if (p.length >= 3 && p[0] == Long.class && p[1] == Long.class && p[2] == w.grant) {
                return c;
            }
        }
        return null;
    }

    private static boolean valid(World w, Object inst) {
        Object r = Refl.call(w.baseValid, inst, Long.valueOf(System.currentTimeMillis() / 1000L));
        return (r instanceof Boolean) && (Boolean) r;
    }

    private static boolean grantIsMember(World w, Object inst) {
        for (Method m : Refl.methods(inst.getClass())) {
            if (!Refl.isStatic(m) && m.getParameterTypes().length == 0
                    && m.getReturnType() == w.grant) {
                Object g = Refl.call(m, inst);
                return g == w.grantMember;
            }
        }
        return true;
    }

    /** 按参数类型给出「解锁后」的能力值。 */
    private static Object valueFor(Class<?> type, String keyName) {
        if (type == boolean.class || type == Boolean.class) {
            return Boolean.TRUE;
        }
        if (type == long.class || type == Long.class) {
            return Long.valueOf(BITRATE);
        }
        if (type == int.class || type == Integer.class) {
            return Integer.valueOf(0);
        }
        if (java.util.Collection.class.isAssignableFrom(type)) {
            if ("screen_quality".equals(keyName)) {
                java.util.ArrayList<Object> l = new java.util.ArrayList<>();
                l.add("general");
                l.add("hd");
                l.add("bluray");
                return l;
            }
            if ("screen_refresh_rate".equals(keyName)) {
                java.util.ArrayList<Object> l = new java.util.ArrayList<>();
                l.add(Integer.valueOf(30));
                l.add(Integer.valueOf(60));
                l.add(Integer.valueOf(90));
                l.add(Integer.valueOf(144));
                return l;
            }
            return null;
        }
        return null;
    }
}
