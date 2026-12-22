package io.github.miam1ku.uuunlocker;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.os.Handler;
import android.os.Looper;
import android.widget.Toast;

import java.lang.reflect.Method;
import java.util.List;
import java.util.concurrent.atomic.AtomicBoolean;

import io.github.libxposed.api.XposedModule;

/** 初始化流程：拿 Context → 命中缓存或结构扫描 → 构建世界模型 → 装 hook。 */
final class Engine {

    static final String TARGET = "com.netease.uuremote";

    private static final AtomicBoolean STARTED = new AtomicBoolean(false);

    private Engine() {
    }

    static void start(final XposedModule mod, final ClassLoader cl, final ApplicationInfo ai) {
        if (cl == null) {
            Xlog.i("classloader 为空，跳过");
            return;
        }
        if (!STARTED.compareAndSet(false, true)) {
            return;
        }
        Thread t = new Thread(() -> {
            try {
                run(mod, cl, ai);
            } catch (Throwable e) {
                Xlog.e("初始化异常", e);
            }
        }, "uu-unlock");
        t.setDaemon(true);
        t.start();
    }

    private static void run(XposedModule mod, ClassLoader cl, ApplicationInfo ai) {
        long t0 = System.currentTimeMillis();
        // 签名伪装最先装：应用的「非官方客户端」检测在启动早期就可能触发，
        // 且它不依赖会员解析结果，扫描失败也要生效
        SigSpoof.install(mod, cl, ai == null ? null : ai.sourceDir,
                Engine.TARGET);

        Context ctx = currentApplication();
        if (ctx == null) {
            // 等 Application 出现：有了 Context 才能读同版本缓存，避免每次启动都全量扫描
            ctx = waitApplication(1500L);
        }
        int versionCode = versionCode(ai);

        Roles roles = ctx == null ? null : Cache.load(ctx, versionCode);
        World world = roles == null ? null : World.build(cl, roles);
        boolean fromCache = world != null;

        if (world == null) {
            if (roles != null) {
                Xlog.i("缓存失效（结构不再匹配），重新扫描");
            }
            List<String> names = DexClasses.collect(ai == null ? null : ai.sourceDir,
                    ai == null ? null : ai.splitSourceDirs);
            Xlog.i("DEX 类表 " + names.size() + " 项");
            final Roles scanned = Discover.scan(cl, names);
            if (scanned == null) {
                Xlog.i("结构特征扫描未命中，模块本次不生效");
                return;
            }
            world = World.build(cl, scanned);
            if (world == null) {
                Xlog.i("世界模型构建失败，模块本次不生效");
                return;
            }
            roles = scanned;
        }

        int hooks = Hooks.install(mod, world);
        Xlog.i((fromCache ? "命中缓存" : "首次扫描") + "，hook=" + hooks
                + "，耗时 " + (System.currentTimeMillis() - t0) + "ms");

        if (ctx != null) {
            Cache.save(ctx, versionCode, roles);
            toast(ctx, "UU远程会员已解锁（2099-12-31）");
        } else {
            // Application 还没创建：等它出现后再写缓存（首次启动免扫描的关键）
            final Roles toSave = roles;
            Thread saver = new Thread(() -> {
                Context late = waitApplication(20000L);
                if (late != null) {
                    Cache.save(late, versionCode, toSave);
                    toast(late, "UU远程会员已解锁（2099-12-31）");
                }
            }, "uu-unlock-cache");
            saver.setDaemon(true);
            saver.start();
        }
    }

    /**
     * versionCode 在 SDK 28+ 是 getLongVersionCode()，旧字段已从公开 SDK 移除；
     * 这里用反射读，避免编译期依赖具体 API 形态。
     */
    private static int versionCode(ApplicationInfo ai) {
        if (ai == null) {
            return -1;
        }
        try {
            Method m = ApplicationInfo.class.getMethod("getLongVersionCode");
            Object v = m.invoke(ai);
            if (v instanceof Long) {
                return (int) ((Long) v).longValue();
            }
        } catch (Throwable ignored) {
        }
        try {
            java.lang.reflect.Field f = ApplicationInfo.class.getField("versionCode");
            Object v = f.get(ai);
            if (v instanceof Integer) {
                return (Integer) v;
            }
        } catch (Throwable ignored) {
        }
        return -1;
    }

    /** ActivityThread.currentApplication() 在进程早期可能为空，短暂轮询即可。 */    private static Context waitApplication(long timeoutMs) {
        long deadline = System.currentTimeMillis() + timeoutMs;
        while (System.currentTimeMillis() < deadline) {
            Context ctx = currentApplication();
            if (ctx != null) {
                return ctx;
            }
            try {
                Thread.sleep(100L);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return null;
            }
        }
        return null;
    }

    private static Context currentApplication() {
        try {
            Class<?> activityThread = Class.forName("android.app.ActivityThread");
            Method m = activityThread.getMethod("currentApplication");
            Object app = m.invoke(null);
            if (app instanceof Context) {
                return (Context) app;
            }
        } catch (Throwable ignored) {
        }
        return null;
    }

    private static void toast(Context ctx, String text) {
        final Context context = ctx;
        if (context == null) {
            return;
        }
        try {
            new Handler(Looper.getMainLooper()).post(() -> {
                try {
                    Toast.makeText(context, text, Toast.LENGTH_SHORT).show();
                } catch (Throwable ignored) {
                }
            });
        } catch (Throwable ignored) {
        }
    }
}
