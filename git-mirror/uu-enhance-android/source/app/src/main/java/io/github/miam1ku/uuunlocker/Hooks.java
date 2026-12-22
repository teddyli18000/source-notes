package io.github.miam1ku.uuunlocker;

import java.lang.reflect.Constructor;
import java.lang.reflect.Executable;
import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;

import io.github.libxposed.api.XposedInterface;
import io.github.libxposed.api.XposedModule;

/** 所有 hook 的安装点。全部使用 libxposed API 102 的拦截器链（interceptor chain）模型。 */
final class Hooks {

    private interface Action {
        Object run(XposedInterface.Chain chain) throws Throwable;
    }

    private final XposedModule mod;
    private final World w;
    private int count;

    private Hooks(XposedModule mod, World w) {
        this.mod = mod;
        this.w = w;
    }

    static int install(XposedModule mod, World w) {
        Hooks h = new Hooks(mod, w);
        h.baseValidity();
        h.grantGetters();
        h.aggregation();
        h.unlockChecks();
        h.mapper();
        h.memberFunctions();
        h.userinfo();
        h.push();
        h.bannerUi();
        h.legacyPromoBannerHint();
        h.selfCheck();
        return h.count;
    }

    private void hook(Executable e, String what, Action action) {
        if (e == null) {
            return;
        }
        try {
            mod.hook(e)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .intercept(action::run);
            count++;
            Xlog.i("hook #" + count + " " + what + " :: " + describe(e));
        } catch (Throwable t) {
            Xlog.e("hook 失败 " + what + " :: " + e, t);
        }
    }

    private static String describe(Executable e) {
        StringBuilder sb = new StringBuilder();
        if (e instanceof Method) {
            Method m = (Method) e;
            sb.append(m.getDeclaringClass().getName()).append('#').append(m.getName());
        } else if (e instanceof Constructor) {
            sb.append(((Constructor<?>) e).getDeclaringClass().getName()).append(".<init>");
        }
        sb.append('(');
        Class<?>[] p = e.getParameterTypes();
        for (int i = 0; i < p.length; i++) {
            if (i > 0) {
                sb.append(',');
            }
            sb.append(p[i].getSimpleName());
        }
        return sb.append(')').toString();
    }

    /** A. 权益有效期判定恒 true（原始：start<=now<end）。 */
    private void baseValidity() {
        hook(w.baseValid, "权益有效期", chain -> {
            chain.proceed();
            return Boolean.TRUE;
        });
    }

    /** B. 各权益的 grant 访问器恒返回 MEMBERSHIP（服务端下发的旧实例也能被纠正）。 */
    private void grantGetters() {
        for (Class<?> c : w.subclasses) {
            if (c == null) {
                continue;
            }
            for (Method m : Refl.methods(c)) {
                if (!Refl.isStatic(m) && m.getParameterTypes().length == 0 && m.getReturnType() == w.grant) {
                    hook(m, "grant=" + c.getSimpleName(), chain -> {
                        chain.proceed();
                        return w.grantMember;
                    });
                }
            }
        }
    }

    /** C. 三个查询汇聚点：null 兜底 + 结果纠正（返回会员版权益实例）。 */
    private void aggregation() {
        for (int i = 0; i < w.aggMethods.size(); i++) {
            final Method m = w.aggMethods.get(i);
            final int keyIdx = w.aggKeyIdx.get(i).intValue();
            final boolean listReturn = Collection.class.isAssignableFrom(m.getReturnType());
            hook(m, listReturn ? "汇聚点(集合)" : "汇聚点(单值)", chain -> {
                Object origin = chain.proceed();
                Object k = keyIdx < chain.getArgs().size() ? chain.getArgs().get(keyIdx) : null;
                Object member = w.craftedFor(k);
                if (member == null) {
                    return origin;
                }
                if (listReturn) {
                    ArrayList<Object> l = new ArrayList<>();
                    l.add(member);
                    return l;
                }
                return member;
            });
        }
    }

    /** D. 解锁判定恒 true（原逻辑 instanceof 能力接口 && 内置开关）。 */
    private void unlockChecks() {
        for (Method m : w.checkMethods) {
            hook(m, "解锁判定", chain -> {
                chain.proceed();
                return Boolean.TRUE;
            });
        }
    }

    /** E. 「权益项 -> 默认权益」映射直接给会员版实例。 */
    private void mapper() {
        hook(w.mapperFn, "默认权益映射", chain -> {
            Object origin = chain.proceed();
            Object member = w.craftedFor(chain.getArg(0));
            return member != null ? member : origin;
        });
    }

    /** F. 会员等级 / 状态 / 到期文案。 */
    private void memberFunctions() {
        if (w.levelFn != null) {
            hook(w.levelFn, "会员等级=GLOBAL_VIP", chain -> {
                chain.proceed();
                return w.globalVip;
            });
        }
        if (w.boolFn != null) {
            hook(w.boolFn, "是否会员=true", chain -> {
                chain.proceed();
                return Boolean.TRUE;
            });
        }
        if (w.stateFn != null) {
            hook(w.stateFn, "会员状态=ACTIVE", chain -> {
                chain.proceed();
                return w.activeState;
            });
        }
        if (w.expiryFn != null) {
            hook(w.expiryFn, "到期文案", chain -> {
                Object a0 = chain.getArg(0);
                if (a0 instanceof Number) {
                    long v = ((Number) a0).longValue();
                    if (v > 1_700_000_000L && v < 3_000_000_000L) {
                        return World.LEVEL_TEXT;
                    }
                }
                return chain.proceed();
            });
        }
    }

    /**
     * G. Userinfo：构造期改参数。
     *
     * Kotlin 的 mask 构造器里，mask 的第 k 位对应第 k+1 个参数，
     * 所以只「或上」要改的那几个参数的位，其余字段保留调用方语义（默认值 / 原值），
     * 不会把 null 塞进本该是 "" 的字符串字段。
     */
    private void userinfo() {
        if (w.userCtor == null) {
            return;
        }
        final int[] forged = new int[]{w.uExpireIdx, w.uMemberTypeIdx, w.uStateIdx};
        final Object[] values = new Object[]{Long.valueOf(World.EXPIRE),
                Integer.valueOf(2), Integer.valueOf(1)};
        hook(w.userCtor, "Userinfo 伪造", chain -> {
            Object[] args = chain.getArgs().toArray();
            if (!argsValid(args, forged)) {
                return chain.proceed();
            }
            int mask = 0;
            if (w.uMaskIdx >= 0 && args[w.uMaskIdx] instanceof Number) {
                mask = ((Number) args[w.uMaskIdx]).intValue();
            }
            for (int i = 0; i < forged.length; i++) {
                int idx = forged[i];
                if (idx <= 0 || idx >= args.length) {
                    continue;
                }
                mask |= 1 << (idx - 1);
                args[idx] = values[i];
            }
            args[w.uMaskIdx] = Integer.valueOf(mask);
            return chain.proceed(args);
        });
    }

    private static boolean argsValid(Object[] args, int[] forged) {
        if (args.length == 0) {
            return false;
        }
        for (int idx : forged) {
            if (idx > 0 && idx >= args.length) {
                return false;
            }
        }
        return true;
    }

    /** H. 拦截「会员到期」推送。 */
    private void push() {
        for (Method m : w.pushMethods) {
            hook(m, "到期推送拦截", chain -> {
                if (!chain.getArgs().isEmpty()) {
                    Object msg = chain.getArg(0);
                    if (msg != null) {
                        String name = msg.getClass().getName();
                        if (name.contains("MemberExpirationKickout") || name.contains("MemberExpiringSoon")) {
                            Xlog.i("拦截推送 " + name);
                            return null;
                        }
                    }
                }
                return chain.proceed();
            });
        }
    }

    /** I. 「我的」页会员横幅 / 铭牌：等级改 GLOBAL_VIP，副标题改到期时间。 */
    private void bannerUi() {
        for (Method m : w.uiMethods) {
            final Class<?>[] pt = m.getParameterTypes();
            final boolean hasDesc = pt.length >= 3
                    && (pt[1] == boolean.class || pt[1] == Boolean.class)
                    && pt[2] == String.class;
            hook(m, hasDesc ? "会员横幅" : "会员铭牌", chain -> {
                Object[] args = chain.getArgs().toArray();
                args[0] = w.globalVip;
                if (hasDesc) {
                    args[1] = Boolean.FALSE;
                    args[2] = World.LEVEL_TEXT;
                }
                return chain.proceed(args);
            });
        }
    }

    /**
     * J. 「开通会员，升级中转传输通道」推广横幅：属于纯 UI 文案，没有稳定结构特征，
     *    只对已验证版本做「类名+方法名」的定点隐藏；不命中就跳过，不影响主功能。
     */
    private void legacyPromoBannerHint() {
        String[][] hints = {{"s9.E0", "m0"}};
        for (String[] hint : hints) {
            Class<?> c = Refl.load(hint[0], w.cl);
            if (c == null) {
                continue;
            }
            for (Method m : Refl.methods(c)) {
                if (m.getName().equals(hint[1]) && m.getReturnType() == void.class) {
                    hook(m, "推广横幅隐藏", chain -> null);
                }
            }
        }
    }

    private void selfCheck() {
        StringBuilder sb = new StringBuilder("自检: ");
        for (int i = 0; i < w.keys.length && i < w.crafted.length; i++) {
            Object inst = w.crafted[i];
            if (inst == null) {
                sb.append(Enums.name(w.keys[i])).append("=null ");
                continue;
            }
            Object end = null;
            for (Method m : Refl.methods(inst.getClass())) {
                if (!Refl.isStatic(m) && m.getParameterTypes().length == 0 && m.getReturnType() == Long.class) {
                    Object v = Refl.call(m, inst);
                    if (end == null || (v instanceof Long && ((Long) v).longValue() > 4_000_000_000L)) {
                        end = v;
                    }
                }
            }
            Object valid = Refl.call(w.baseValid, inst, Long.valueOf(System.currentTimeMillis() / 1000L));
            sb.append(Enums.name(w.keys[i])).append("{end=").append(end)
                    .append(",valid=").append(valid).append("} ");
        }
        Xlog.i(sb.toString());
    }
}
