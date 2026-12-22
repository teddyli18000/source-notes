package io.github.miam1ku.uuunlocker;

import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Member;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.util.ArrayList;
import java.util.List;

/** 反射小工具，全部做了异常兜底（模块不允许因为一个失败点整条链断掉）。 */
final class Refl {

    private Refl() {
    }

    static Class<?> load(String name, ClassLoader cl) {
        if (name == null || name.length() == 0) {
            return null;
        }
        try {
            return Class.forName(name, false, cl);
        } catch (Throwable t) {
            return null;
        }
    }

    static Method[] methods(Class<?> c) {
        try {
            return c.getDeclaredMethods();
        } catch (Throwable t) {
            return new Method[0];
        }
    }

    static Constructor<?>[] ctors(Class<?> c) {
        try {
            return c.getDeclaredConstructors();
        } catch (Throwable t) {
            return new Constructor<?>[0];
        }
    }

    static Field[] fields(Class<?> c) {
        try {
            return c.getDeclaredFields();
        } catch (Throwable t) {
            return new Field[0];
        }
    }

    static boolean isStatic(Member m) {
        return Modifier.isStatic(m.getModifiers());
    }

    static boolean isAbstract(Member m) {
        return Modifier.isAbstract(m.getModifiers());
    }

    static Object call(Method m, Object receiver, Object... args) {
        if (m == null) {
            return null;
        }
        try {
            m.setAccessible(true);
            return m.invoke(receiver, args);
        } catch (InvocationTargetException ite) {
            Throwable cause = ite.getTargetException();
            Xlog.e("invoke " + m.getName() + " threw " + cause, cause);
        } catch (Throwable t) {
            Xlog.e("invoke " + m + " failed", t);
        }
        return null;
    }

    static Object construct(Constructor<?> c, Object... args) {
        if (c == null) {
            return null;
        }
        try {
            c.setAccessible(true);
            return c.newInstance(args);
        } catch (InvocationTargetException ite) {
            Throwable cause = ite.getTargetException();
            Xlog.e("new " + c.getDeclaringClass().getSimpleName() + " threw " + cause, cause);
        } catch (Throwable t) {
            Xlog.e("new " + c + " failed", t);
        }
        return null;
    }

    /** 按参数类型挑构造器。 */
    static Constructor<?> findCtor(Class<?> c, int paramCount, Class<?>... types) {
        for (Constructor<?> ct : ctors(c)) {
            Class<?>[] p = ct.getParameterTypes();
            if (p.length != paramCount) {
                continue;
            }
            boolean ok = true;
            for (int i = 0; i < types.length; i++) {
                if (types[i] != null && p[i] != types[i]) {
                    ok = false;
                    break;
                }
            }
            if (ok) {
                return ct;
            }
        }
        return null;
    }

    static List<Method> allMethods(List<Class<?>> classes) {
        List<Method> out = new ArrayList<>();
        for (Class<?> c : classes) {
            for (Method m : methods(c)) {
                out.add(m);
            }
        }
        return out;
    }

    static String desc(Method m) {
        StringBuilder sb = new StringBuilder();
        sb.append(m.getDeclaringClass().getName()).append('#').append(m.getName()).append('(');
        Class<?>[] p = m.getParameterTypes();
        for (int i = 0; i < p.length; i++) {
            if (i > 0) {
                sb.append(',');
            }
            sb.append(p[i].getSimpleName());
        }
        return sb.append(")->").append(m.getReturnType().getSimpleName()).toString();
    }
}
