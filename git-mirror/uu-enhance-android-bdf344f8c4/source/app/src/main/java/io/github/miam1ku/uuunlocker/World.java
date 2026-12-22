package io.github.miam1ku.uuunlocker;

import java.lang.reflect.Constructor;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;

/**
 * 「世界模型」：把扫描出来的角色类解析成可用的方法/字段/实例。
 *
 * 这里所有定位都靠类型与形状，不读任何混淆名：
 *   - 权益查询汇聚点：静态方法，参数含 (权益项枚举, long) 相邻组合，返回权益基类或集合
 *   - 解锁判定：静态方法，(权益基类) -> boolean
 *   - 会员等级/状态：静态方法，(Userinfo) -> 等级枚举 / 状态枚举 / boolean
 *   - 到期文案：静态方法 (long, String) -> String
 *   - Userinfo 构造器：首参 int（Kotlin 合成 mask 构造器）
 */
final class World {

    static final long EXPIRE = 4102444799L;
    static final String LEVEL_TEXT = "有效期至 2099-12-31";

    ClassLoader cl;

    Class<?> grant;
    Class<?> key;
    Class<?> base;
    Class<?> level;
    Class<?> state;
    Class<?> user;
    Class<?> mfns;
    Class<?> mapper;
    Class<?> agg;
    Class<?> check;
    Class<?> push;
    Class<?> pushMsg;
    Class<?> ui;

    Object grantMember;
    Object globalVip;
    Object personalVip;
    Object activeState;

    Object[] keys = new Object[0];
    Class<?>[] subclasses = new Class<?>[0];
    Object[] crafted = new Object[0];

    Method baseValid;
    Method mapperFn;
    Method levelFn;
    Method boolFn;
    Method stateFn;
    Method expiryFn;

    final List<Method> aggMethods = new ArrayList<>();
    final List<Integer> aggKeyIdx = new ArrayList<>();
    final List<Method> checkMethods = new ArrayList<>();
    final List<Method> pushMethods = new ArrayList<>();
    final List<Method> uiMethods = new ArrayList<>();

    Constructor<?> userCtor;
    int uMaskIdx = -1;
    int uExpireIdx = -1;
    int uMemberTypeIdx = -1;
    int uStateIdx = -1;

    private World(ClassLoader cl) {
        this.cl = cl;
    }

    static World build(ClassLoader cl, Roles r) {
        if (r == null) {
            return null;
        }
        World w = new World(cl);
        w.grant = Refl.load(r.get(Roles.GRANT), cl);
        w.key = Refl.load(r.get(Roles.KEY), cl);
        w.base = Refl.load(r.get(Roles.BASE), cl);
        w.level = Refl.load(r.get(Roles.LEVEL), cl);
        if (w.grant == null || w.key == null || w.base == null || w.level == null) {
            Xlog.i("角色类加载失败: " + r);
            return null;
        }
        w.grantMember = Enums.find(w.grant, "MEMBERSHIP");
        w.globalVip = Enums.find(w.level, "GLOBAL_VIP");
        w.personalVip = Enums.find(w.level, "PERSONAL_VIP");
        w.state = Refl.load(r.get(Roles.STATE), cl);
        if (w.state != null) {
            w.activeState = Enums.find(w.state, "ACTIVE");
        }
        if (w.grantMember == null || w.globalVip == null) {
            Xlog.i("枚举常量缺失 grant.get(MEMBERSHIP)=" + w.grantMember + " level.get(GLOBAL_VIP)=" + w.globalVip);
            return null;
        }

        w.keys = Enums.constants(w.key);
        if (w.keys.length == 0) {
            return null;
        }

        // 权益基类里的 (long)->boolean 有效期判定
        for (Method m : Refl.methods(w.base)) {
            Class<?>[] p = m.getParameterTypes();
            if (!Modifier.isStatic(m.getModifiers()) && p.length == 1 && p[0] == long.class
                    && m.getReturnType() == boolean.class) {
                w.baseValid = m;
                break;
            }
        }
        if (w.baseValid == null) {
            Xlog.i("权益基类缺少 (long)->boolean 判定方法");
            return null;
        }

        // 权益项 -> 默认权益实例
        w.mapper = Refl.load(r.get(Roles.MAPPER), cl);
        if (w.mapper != null) {
            for (Method m : Refl.methods(w.mapper)) {
                Class<?>[] p = m.getParameterTypes();
                if (Modifier.isStatic(m.getModifiers()) && p.length == 1 && p[0] == w.key
                        && m.getReturnType() == w.base) {
                    w.mapperFn = m;
                    break;
                }
            }
        }
        if (w.mapperFn == null) {
            Xlog.i("未找到「权益项 -> 默认权益」映射函数");
            return null;
        }

        // 每个权益项：拿到默认实例的类型，造一个会员版实例
        w.subclasses = new Class<?>[w.keys.length];
        w.crafted = new Object[w.keys.length];
        int ok = 0;
        for (int i = 0; i < w.keys.length; i++) {
            Object def = Refl.call(w.mapperFn, null, w.keys[i]);
            if (def == null) {
                continue;
            }
            w.subclasses[i] = def.getClass();
            w.crafted[i] = Craft.build(w, w.keys[i], def.getClass());
            if (w.crafted[i] != null) {
                ok++;
            }
        }
        Xlog.i("会员权益实例构建 " + ok + "/" + w.keys.length);

        // 汇聚点 / 判定 / 会员工具函数 / Userinfo / 推送 / UI
        w.resolveAggregation(r);
        w.resolveChecks(r);
        w.resolveMemberFns(r);
        w.resolveUserinfo();
        w.resolvePush(r);
        w.resolveUi(r);

        Xlog.i("世界模型: 权益项=" + w.keys.length
                + " 汇聚点=" + w.aggMethods.size()
                + " 判定=" + w.checkMethods.size()
                + " 会员函数=" + (w.levelFn != null) + "/" + (w.stateFn != null) + "/" + (w.boolFn != null)
                + " 到期文案=" + (w.expiryFn != null)
                + " 推送=" + w.pushMethods.size()
                + " UI=" + w.uiMethods.size()
                + " Userinfo掩码参数=" + w.uMaskIdx
                + " 到期参数=" + w.uExpireIdx
                + " 会员类型参数=" + w.uMemberTypeIdx
                + " 状态参数=" + w.uStateIdx);
        return w;
    }

    private void resolveAggregation(Roles r) {
        agg = Refl.load(r.get(Roles.AGG), cl);
        if (agg == null) {
            return;
        }
        for (Method m : Refl.methods(agg)) {
            if (!Modifier.isStatic(m.getModifiers())) {
                continue;
            }
            Class<?> ret = m.getReturnType();
            if (ret != base && !Collection.class.isAssignableFrom(ret)) {
                continue;
            }
            Class<?>[] p = m.getParameterTypes();
            for (int j = 0; j + 1 < p.length; j++) {
                if (p[j] == key && p[j + 1] == long.class) {
                    aggMethods.add(m);
                    aggKeyIdx.add(Integer.valueOf(j));
                    break;
                }
            }
        }
    }

    private void resolveChecks(Roles r) {
        check = Refl.load(r.get(Roles.CHECK), cl);
        if (check == null) {
            return;
        }
        for (Method m : Refl.methods(check)) {
            if (!Modifier.isStatic(m.getModifiers())) {
                continue;
            }
            Class<?>[] p = m.getParameterTypes();
            if (p.length == 1 && p[0] == base && m.getReturnType() == boolean.class) {
                checkMethods.add(m);
            }
        }
    }

    private void resolveMemberFns(Roles r) {
        mfns = Refl.load(r.get(Roles.MFNS), cl);
        user = Refl.load(r.get(Roles.USER), cl);
        if (mfns == null || user == null) {
            return;
        }
        for (Method m : Refl.methods(mfns)) {
            if (!Modifier.isStatic(m.getModifiers())) {
                continue;
            }
            Class<?>[] p = m.getParameterTypes();
            Class<?> ret = m.getReturnType();
            if (p.length == 1 && p[0] == user) {
                if (ret == level && levelFn == null) {
                    levelFn = m;
                } else if (ret == boolean.class && boolFn == null) {
                    boolFn = m;
                } else if (state != null && ret == state && stateFn == null) {
                    stateFn = m;
                }
            }
            if (p.length == 2 && p[0] == long.class && p[1] == String.class && ret == String.class
                    && expiryFn == null) {
                expiryFn = m;
            }
        }
    }

    private void resolveUserinfo() {
        if (user == null) {
            return;
        }
        for (Constructor<?> c : Refl.ctors(user)) {
            Class<?>[] p = c.getParameterTypes();
            if (p.length >= 6 && p[0] == int.class) {
                userCtor = c;
                break;
            }
        }
        if (userCtor == null) {
            Xlog.i("Userinfo 没找到 Kotlin 合成构造器，跳过字段伪造");
            return;
        }
        uMaskIdx = 0;
        Class<?>[] p = userCtor.getParameterTypes();
        for (int i = 3; i < p.length; i++) {
            if (p[i] == Long.class && uExpireIdx < 0) {
                uExpireIdx = i;
            }
        }
        calibrate();
    }

    /**
     * 参数位「自校准」：分别把每个 int 参数置 1 造探针，
     * 用等级/状态函数反查哪个参数位是 memberType、哪个是状态位。
     * 这样即使字段顺序变了也不需要改代码。
     */
    private void calibrate() {
        Class<?>[] p = userCtor.getParameterTypes();
        for (int i = 1; i < p.length; i++) {
            if (p[i] != int.class) {
                continue;
            }
            if (uMemberTypeIdx >= 0 && uStateIdx >= 0) {
                break;
            }
            Object probe = probe(i, 1);
            if (probe == null) {
                continue;
            }
            if (uMemberTypeIdx < 0 && levelFn != null) {
                Object lv = Refl.call(levelFn, null, probe);
                if (lv != null && lv == personalVip) {
                    uMemberTypeIdx = i;
                }
            }
            if (uStateIdx < 0 && stateFn != null) {
                Object st = Refl.call(stateFn, null, probe);
                if (st != null && st == activeState) {
                    uStateIdx = i;
                }
            }
        }
        if (uMemberTypeIdx < 0) {
            Xlog.i("memberType 参数位校准失败，仅伪造到期时间");
        }
        if (uStateIdx < 0) {
            Xlog.i("会员状态参数位校准失败，仅伪造到期时间");
        }
    }

    private Object probe(int intIdx, int value) {
        Class<?>[] p = userCtor.getParameterTypes();
        Object[] args = new Object[p.length];
        for (int i = 0; i < p.length; i++) {
            Class<?> t = p[i];
            if (i == 0) {
                args[i] = Integer.valueOf(-1);
            } else if (t == int.class || t == Integer.class) {
                args[i] = Integer.valueOf(i == intIdx ? value : 7);
            } else if (t == String.class) {
                args[i] = "";
            } else if (t == Long.class || t == long.class) {
                args[i] = Long.valueOf(0L);
            } else if (t == boolean.class || t == Boolean.class) {
                args[i] = Boolean.FALSE;
            } else {
                args[i] = null;
            }
        }
        return Refl.construct(userCtor, args);
    }

    /** 所有「消费 PushMsg」的分发器都挂上，只按消息类型拦截到期推送。 */
    private void resolvePush(Roles r) {
        pushMsg = Refl.load("com.remote.streamer.push.PushMsg", cl);
        String joined = r.get(Roles.PUSH);
        if (pushMsg == null || joined == null) {
            return;
        }
        for (String name : joined.split(",")) {
            Class<?> c = Refl.load(name.trim(), cl);
            if (c == null) {
                continue;
            }
            for (Method m : Refl.methods(c)) {
                Class<?>[] p = m.getParameterTypes();
                if (p.length == 1 && p[0] == pushMsg) {
                    pushMethods.add(m);
                }
            }
        }
    }

    private void resolveUi(Roles r) {
        ui = Refl.load(r.get(Roles.UI), cl);
        if (ui == null) {
            return;
        }
        for (Method m : Refl.methods(ui)) {
            if (!Modifier.isStatic(m.getModifiers())) {
                continue;
            }
            Class<?>[] p = m.getParameterTypes();
            if (p.length >= 1 && p[0] == level && m.getReturnType() == void.class) {
                uiMethods.add(m);
            }
        }
    }

    Object craftedFor(Object keyObj) {
        if (keyObj == null) {
            return null;
        }
        for (int i = 0; i < keys.length; i++) {
            if (keys[i] == keyObj || keys[i].equals(keyObj)) {
                return crafted[i];
            }
        }
        return null;
    }
}
