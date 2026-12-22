package io.github.miam1ku.uuunlocker;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.Enumeration;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;

/**
 * 直接从 APK 里的 classes*.dex 的类型表读出「全部类名」，不依赖 BaseDexClassLoader 的隐藏字段，
 * 也不依赖 ClassLoader.loadClass 的加载顺序。这是本模块「抗更新」的基础设施：
 * 版本一变，混淆名全变，但 DEX 结构解析方式不变。
 */
final class DexClasses {

    private DexClasses() {
    }

    static List<String> collect(String apkPath, String[] splitPaths) {
        Set<String> out = new LinkedHashSet<>(1 << 14);
        if (apkPath != null) {
            readZip(apkPath, out);
        }
        if (splitPaths != null) {
            for (String p : splitPaths) {
                readZip(p, out);
            }
        }
        return new ArrayList<>(out);
    }

    private static void readZip(String path, Set<String> out) {
        ZipFile zf = null;
        try {
            zf = new ZipFile(path);
            Enumeration<? extends ZipEntry> en = zf.entries();
            while (en.hasMoreElements()) {
                ZipEntry e = en.nextElement();
                String n = e.getName();
                if (!n.endsWith(".dex") || !n.startsWith("classes")) {
                    continue;
                }
                byte[] data;
                try {
                    data = readAll(zf.getInputStream(e));
                } catch (Throwable t) {
                    Xlog.e("read dex entry " + n + " failed", t);
                    continue;
                }
                try {
                    parseDexTypes(data, out);
                } catch (Throwable t) {
                    Xlog.e("parse dex " + n + " failed", t);
                }
            }
        } catch (Throwable t) {
            Xlog.e("open apk " + path + " failed", t);
        } finally {
            if (zf != null) {
                try {
                    zf.close();
                } catch (Throwable ignored) {
                }
            }
        }
    }

    private static byte[] readAll(InputStream in) throws IOException {
        try {
            ByteArrayOutputStream bos = new ByteArrayOutputStream(1 << 20);
            byte[] buf = new byte[1 << 16];
            int r;
            while ((r = in.read(buf)) > 0) {
                bos.write(buf, 0, r);
            }
            return bos.toByteArray();
        } finally {
            try {
                in.close();
            } catch (Throwable ignored) {
            }
        }
    }

    /**
     * 解析 DEX 头部 → class_defs → 类名字符串。
     * 用 class_defs 而不是 type_ids：前者只包含「本 dex 真正定义的类」，
     * 不会把 java./android. 之类的外部引用也算进来。
     */
    private static void parseDexTypes(byte[] d, Set<String> out) {
        if (d == null || d.length < 0x70) {
            return;
        }
        if (d[0] != 'd' || d[1] != 'e' || d[2] != 'x' || d[3] != '\n') {
            return;
        }
        long stringIdsSize = le32(d, 0x38);
        long stringIdsOff = le32(d, 0x3C);
        long typeIdsSize = le32(d, 0x40);
        long typeIdsOff = le32(d, 0x44);
        long classDefsSize = le32(d, 0x60);
        long classDefsOff = le32(d, 0x64);
        if (stringIdsOff <= 0 || typeIdsOff <= 0 || typeIdsSize <= 0) {
            return;
        }
        if (stringIdsOff + stringIdsSize * 4 > d.length || typeIdsOff + typeIdsSize * 4 > d.length) {
            return;
        }
        if (classDefsOff <= 0 || classDefsSize <= 0 || classDefsOff + classDefsSize * 32 > d.length) {
            return;
        }
        for (long i = 0; i < classDefsSize; i++) {
            long typeIdx = le32(d, (int) (classDefsOff + i * 32));
            if (typeIdx < 0 || typeIdx >= typeIdsSize) {
                continue;
            }
            long stringIdx = le32(d, (int) (typeIdsOff + typeIdx * 4));
            if (stringIdx < 0 || stringIdx >= stringIdsSize) {
                continue;
            }
            long dataOff = le32(d, (int) (stringIdsOff + stringIdx * 4));
            if (dataOff <= 0 || dataOff >= d.length) {
                continue;
            }
            String desc;
            try {
                desc = mutf8(d, (int) dataOff);
            } catch (Throwable t) {
                continue;
            }
            if (desc.length() > 3 && desc.charAt(0) == 'L' && desc.endsWith(";")) {
                out.add(desc.substring(1, desc.length() - 1).replace('/', '.'));
            }
        }
    }

    private static long le32(byte[] d, int off) {
        return ((long) (d[off] & 0xFF))
                | ((long) (d[off + 1] & 0xFF) << 8)
                | ((long) (d[off + 2] & 0xFF) << 16)
                | ((long) (d[off + 3] & 0xFF) << 24);
    }

    /** 解码 DEX 的 MUTF-8 字符串（跳过 uleb128 长度）。 */
    private static String mutf8(byte[] d, int off) {
        int len = 0;
        int shift = 0;
        int i = off;
        while (true) {
            int b = d[i++] & 0xFF;
            len |= (b & 0x7F) << shift;
            if ((b & 0x80) == 0) {
                break;
            }
            shift += 7;
            if (shift > 28) {
                break;
            }
        }
        StringBuilder sb = new StringBuilder(len > 0 && len < 512 ? len : 64);
        while (sb.length() < len && i < d.length) {
            int a = d[i++] & 0xFF;
            if (a < 0x80) {
                sb.append((char) a);
            } else if ((a & 0xE0) == 0xC0) {
                int b = d[i++] & 0xFF;
                sb.append((char) (((a & 0x1F) << 6) | (b & 0x3F)));
            } else {
                int b = d[i++] & 0xFF;
                int c = d[i++] & 0xFF;
                sb.append((char) (((a & 0x0F) << 12) | ((b & 0x3F) << 6) | (c & 0x3F)));
            }
        }
        return sb.toString();
    }
}
