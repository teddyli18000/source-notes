package io.github.miam1ku.uuunlocker;

import io.github.libxposed.api.XposedModule;

/**
 * libxposed API 102 模块入口。
 * 入口类由 META-INF/xposed/java_init.list 注册，无需任何桌面 UI。
 */
public final class ModuleMain extends XposedModule {

    @Override
    public void onModuleLoaded(ModuleLoadedParam param) {
        Xlog.attach(this);
        Xlog.i("模块已加载: process=" + param.getProcessName()
                + " api=" + getApiVersion()
                + " framework=" + getFrameworkName() + " " + getFrameworkVersion());
    }

    @Override
    public void onPackageReady(PackageReadyParam param) {
        Xlog.attach(this);
        try {
            if (!Engine.TARGET.equals(param.getPackageName())) {
                return;
            }
            Xlog.i("目标包就绪: " + param.getPackageName()
                    + " first=" + param.isFirstPackage());
            Engine.start(this, param.getClassLoader(), param.getApplicationInfo());
        } catch (Throwable t) {
            Xlog.e("onPackageReady 异常", t);
        }
    }
}
