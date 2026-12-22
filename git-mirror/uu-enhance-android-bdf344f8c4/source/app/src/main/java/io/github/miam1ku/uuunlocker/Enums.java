package io.github.miam1ku.uuunlocker;

import java.lang.reflect.Field;
import java.lang.reflect.Method;

/**
 * 枚举访问工具。
 *
 * 优先走静态 values() 反射，而不是 Class.getEnumConstants()：
 * 某些版本的 R8 会把 ACC_ENUM 标志位清掉（类仍然是 java.lang.Enum 子类），
 * 这时 isEnum()/getEnumConstants() 会失效，但 values() 永远可用。
 */
final class Enums {

    private Enums() {
    }

    static Object[] constants(Class<?> c) {
        if (c == null) {
            return new Object[0];
        }
        try {
            Method m = c.getDeclaredMethod("values");
            m.setAccessible(true);
            Object v = m.invoke(null);
            if (v instanceof Object[]) {
                Object[] arr = (Object[]) v;
                if (arr.length > 0 && arr[0] instanceof Enum) {
                    return arr;
                }
            }
        } catch (Throwable ignored) {
        }
        try {
            Object[] arr = c.getEnumConstants();
            if (arr != null) {
                return arr;
            }
        } catch (Throwable ignored) {
        }
        return new Object[0];
    }

    static String name(Object constant) {
        if (constant == null) {
            return null;
        }
        if (constant instanceof Enum) {
            return ((Enum<?>) constant).name();
        }
        try {
            Field f = constant.getClass().getDeclaredField("name");
            f.setAccessible(true);
            Object v = f.get(constant);
            if (v instanceof String) {
                return (String) v;
            }
        } catch (Throwable ignored) {
        }
        return null;
    }

    static Object find(Class<?> c, String name) {
        for (Object o : constants(c)) {
            if (name.equals(name(o))) {
                return o;
            }
        }
        return null;
    }
}
