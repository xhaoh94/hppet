import { useMemo, useState } from "react";
import { open } from "@tauri-apps/plugin-dialog";
import { revealItemInDir } from "@tauri-apps/plugin-opener";
import {
  ChevronDown,
  Cpu,
  Download,
  FolderOpen,
  FolderSearch,
  Info,
  Palette,
  Power,
  RefreshCw,
  Rocket,
  ShieldCheck,
} from "lucide-react";

import {
  Badge,
  Button,
  Card,
  Input,
  PageHeader,
  Spinner,
  Switch,
} from "../components/ui";
import { cn, formatBytes, formatDate, isAndroid, isLinux, isWindows } from "../lib/utils";
import { useApp } from "../store/useApp";

function AndroidKernelCard() {
  const settings = useApp((s) => s.settings);
  const builtinVersion = useApp((s) => s.androidBuiltinVersion);
  const kernels = useApp((s) => s.androidKernels);
  const loading = useApp((s) => s.androidKernelsLoading);
  const downloading = useApp((s) => s.androidDownloading);
  const restartPending = useApp((s) => s.androidKernelRestartPending);
  const loadKernels = useApp((s) => s.loadAndroidKernels);
  const installKernel = useApp((s) => s.installAndroidKernel);
  const useKernel = useApp((s) => s.useAndroidKernel);
  const resetKernel = useApp((s) => s.resetAndroidKernel);
  const restartAndroid = useApp((s) => s.restartAndroid);
  const [open, setOpen] = useState(false);

  const currentLabel = settings.androidKernelVersion
    ? settings.androidKernelVersion
    : `内置 ${builtinVersion}`;

  const toggle = () => {
    const next = !open;
    setOpen(next);
    if (next && kernels.length === 0) loadKernels();
  };

  return (
    <Card className="overflow-hidden">
      <button
        type="button"
        onClick={toggle}
        className="flex w-full items-center justify-between gap-3 px-4 py-3.5 text-left transition-colors hover:bg-hover-weak md:px-5"
      >
        <div className="flex min-w-0 items-center gap-2.5">
          <Cpu size={15} className="shrink-0 text-brand" />
          <div className="min-w-0">
            <div className="flex items-center gap-2 text-[13.5px] font-medium text-body">
              <span>内核版本</span>
              <Badge tone="brand">{currentLabel}</Badge>
            </div>
            <div className="mt-0.5 truncate text-[11.5px] text-muted">
              可在线下载并切换内置 EasyTier 版本
            </div>
          </div>
        </div>
        <ChevronDown
          size={15}
          className={cn(
            "shrink-0 text-muted transition-transform duration-200",
            open && "rotate-180",
          )}
        />
      </button>

      {open && (
        <>
          <div className="flex items-center justify-between border-t border-line/70 px-4 py-2 md:px-5">
            <span className="text-[11.5px] text-muted">
              切换会断开当前组网，需退出后重新打开应用
            </span>
            <Button
              size="sm"
              variant="ghost"
              icon={
                <RefreshCw size={13} className={loading ? "animate-spin" : ""} />
              }
              onClick={loadKernels}
            />
          </div>

          {restartPending && (
            <div className="mx-4 mb-3 mt-1 rounded-lg border border-warn/25 bg-warn/10 px-3 py-2.5">
              <div className="text-[12px] leading-relaxed text-warn">
                新内核的选择已保存，退出应用并重新打开 hppet 后生效。
              </div>
              <Button
                size="sm"
                variant="outline"
                className="mt-2"
                icon={<Power size={13} />}
                onClick={restartAndroid}
              >
                退出应用
              </Button>
            </div>
          )}

          <div className="divide-y divide-line/50 border-t border-line/70">
            <div className="flex items-center justify-between gap-3 px-4 py-3 md:px-5">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-[13px] text-body">内置内核</span>
                  <Badge>v{builtinVersion}</Badge>
                  {!settings.androidKernelVersion && <Badge tone="ok">当前</Badge>}
                </div>
                <div className="mt-0.5 text-[11.5px] text-muted">
                  随 APK 提供，不占用额外下载空间
                </div>
              </div>
              {settings.androidKernelVersion ? (
                <Button
                  size="sm"
                  variant="outline"
                  loading={downloading === "builtin"}
                  disabled={!!downloading && downloading !== "builtin"}
                  onClick={resetKernel}
                >
                  使用
                </Button>
              ) : null}
            </div>

            {loading && kernels.length === 0 && (
              <div className="flex items-center justify-center gap-2 px-4 py-10 text-[13px] text-muted">
                <Spinner /> 正在获取内核版本…
              </div>
            )}

            {!loading && kernels.length === 0 && (
              <div className="px-4 py-8 text-center text-[12.5px] leading-relaxed text-muted">
                没有拿到内核版本，可能是网络或 GitHub 限流。
                <br />
                稍后点右上角刷新。
              </div>
            )}

            {kernels.map((kernel) => {
              const current = kernel.current;
              const busy = downloading === kernel.version;
              return (
                <div
                  key={kernel.tag}
                  className="flex items-center justify-between gap-3 px-4 py-3 md:px-5"
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-[13px] text-body">
                        {kernel.version}
                      </span>
                      {kernel.prerelease && <Badge tone="warn">预览</Badge>}
                      {kernel.installed && <Badge tone="ok">已下载</Badge>}
                      {current && <Badge tone="brand">当前</Badge>}
                    </div>
                    <div className="mt-0.5 text-[11.5px] text-muted">
                      {formatDate(kernel.publishedAt)}
                      {kernel.assetSize > 0 && ` · ${formatBytes(kernel.assetSize)}`}
                    </div>
                  </div>

                  <div className="flex shrink-0 items-center gap-2">
                    {kernel.installed && !current ? (
                      <Button
                        size="sm"
                        variant="outline"
                        loading={busy}
                        disabled={!!downloading && !busy}
                        onClick={() => useKernel(kernel.version)}
                      >
                        使用
                      </Button>
                    ) : !current ? (
                      <Button
                        size="sm"
                        variant="primary"
                        loading={busy}
                        disabled={!!downloading && !busy}
                        icon={<Download size={13} />}
                        onClick={() =>
                          installKernel(
                            kernel.version,
                            kernel.downloadUrl,
                            kernel.sha256,
                          )
                        }
                      >
                        下载
                      </Button>
                    ) : null}
                  </div>
                </div>
              );
            })}
          </div>
        </>
      )}
    </Card>
  );
}

export function Settings() {
  const settings = useApp((s) => s.settings);
  const autostart = useApp((s) => s.autostart);
  const elevated = useApp((s) => s.elevated);
  const relaunch = useApp((s) => s.relaunch);
  const updateSettings = useApp((s) => s.updateSettings);
  const toggleAutostart = useApp((s) => s.toggleAutostart);
  const kernels = useApp((s) => s.kernels);
  const loading = useApp((s) => s.kernelsLoading);
  const loadKernels = useApp((s) => s.loadKernels);
  const downloading = useApp((s) => s.downloading);
  const installKernel = useApp((s) => s.installKernel);
  const notify = useApp((s) => s.notify);

  const [channel, setChannel] = useState<"stable" | "preview">("stable");
  const [kernelOpen, setKernelOpen] = useState(false);
  const theme = useApp((s) => s.theme);
  const setTheme = useApp((s) => s.setTheme);
  const appVersion = useApp((s) => s.appVersion);

  const filtered = useMemo(
    () => kernels.filter((k) => k.channel === channel),
    [kernels, channel],
  );

  const pickCore = async () => {
    try {
      const picked = await open({
        multiple: false,
        directory: false,
        ...(isWindows
          ? { filters: [{ name: "Easytier Core", extensions: ["exe"] }] }
          : {}),
      });
      if (typeof picked === "string") {
        await updateSettings({ corePath: picked });
        notify("ok", "已切换内核");
      }
    } catch (err) {
      notify("err", String(err));
    }
  };

  return (
    <div className="space-y-4">
      <PageHeader
        title="设置"
        desc={
          isAndroid
            ? "内核版本、连接行为与外观主题"
            : "内核版本、开机自启与外观主题"
        }
      />

      {!isAndroid && (
        <>
      <Card className="p-5">
        <div className="flex items-center gap-2">
          <Cpu size={15} className="text-brand" />
          <span className="text-[14px] font-medium text-body">Easytier 内核</span>
          {settings.corePath ? (
            <Badge tone="ok">已就绪</Badge>
          ) : (
            <Badge tone="warn">未选择</Badge>
          )}
        </div>

        <div className="mt-3 flex gap-2">
          <Input
            readOnly
            value={settings.corePath}
            placeholder={isWindows ? "尚未选择 easytier-core.exe" : "尚未选择 easytier-core"}
            className="h-9 font-mono text-[12px]"
          />
          <Button icon={<FolderOpen size={14} />} onClick={pickCore}>
            选择
          </Button>
          {settings.corePath && (
            <Button
              icon={<FolderSearch size={14} />}
              onClick={() =>
                revealItemInDir(settings.corePath).catch((err) =>
                  notify("err", String(err)),
                )
              }
            >
              目录
            </Button>
          )}
        </div>
        <p className="mt-2 text-[12px] leading-relaxed text-muted">
          这是 hppet 实际调用的内核二进制。可以在下方一键下载官方版本，也可以手动选择已有的
          {isWindows ? "easytier-core.exe" : "easytier-core"}。
        </p>
      </Card>

      <Card className="overflow-hidden">
        <button
          onClick={() => {
            const next = !kernelOpen;
            setKernelOpen(next);
            if (next && kernels.length === 0) loadKernels();
          }}
          className="flex w-full items-center justify-between gap-3 px-5 py-3 text-left transition-colors hover:bg-hover-weak"
        >
          <div className="flex min-w-0 items-center gap-2 text-[13.5px] font-medium text-body">
            <Download size={15} className="shrink-0 text-brand" />
            <span className="shrink-0">内核版本</span>
            <span className="truncate text-[11.5px] font-normal text-muted">
              {settings.corePath
                ? `当前 ${settings.corePath.replace(/\\/g, "/").split("/").slice(-2, -1)[0] ?? ""}`
                : "未安装"}
            </span>
          </div>
          <ChevronDown
            size={15}
            className={cn(
              "shrink-0 text-muted transition-transform duration-200",
              kernelOpen && "rotate-180",
            )}
          />
        </button>

        {kernelOpen && (
          <>
            <div className="flex items-center justify-between border-t border-line/70 px-5 py-2">
              <div className="flex rounded-lg border border-line bg-ink/50 p-0.5">
                {(["stable", "preview"] as const).map((key) => (
                  <button
                    key={key}
                    onClick={() => setChannel(key)}
                    className={
                      channel === key
                        ? "rounded-md bg-hover px-3 py-1 text-[12px] font-medium text-body"
                        : "rounded-md px-3 py-1 text-[12px] text-muted hover:text-dim"
                    }
                  >
                    {key === "stable" ? "稳定版" : "预览版"}
                  </button>
                ))}
              </div>
              <Button
                size="sm"
                variant="ghost"
                icon={<RefreshCw size={13} className={loading ? "animate-spin" : ""} />}
                onClick={loadKernels}
              />
            </div>

            <div className="max-h-[288px] overflow-y-auto">
          {loading && filtered.length === 0 && (
            <div className="flex items-center justify-center gap-2 py-12 text-[13px] text-muted">
              <Spinner /> 正在获取版本列表…
            </div>
          )}

          {!loading && filtered.length === 0 && (
            <div className="px-5 py-10 text-center text-[13px] text-muted">
              没有拿到版本数据，可能是网络或 GitHub 限流，稍后点右上角刷新。
            </div>
          )}

          <div className="divide-y divide-line/50">
            {filtered.map((kernel) => {
              const normalizedCorePath = settings.corePath.split(String.fromCharCode(92)).join("/");
              const current =
                !!normalizedCorePath &&
                normalizedCorePath.includes(`/${kernel.tag}/`);
              return (
                <div
                  key={kernel.tag}
                  className="flex items-center justify-between gap-3 px-5 py-2.5 transition-colors hover:bg-hover-weak"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-[13px] text-body">{kernel.tag}</span>
                      {kernel.channel === "preview" && <Badge tone="warn">预览</Badge>}
                      {kernel.installed && <Badge tone="ok">已安装</Badge>}
                      {current && <Badge tone="brand">当前</Badge>}
                    </div>
                    <div className="mt-0.5 text-[11.5px] text-muted">
                      {formatDate(kernel.publishedAt)}
                      {kernel.assetSize > 0 && ` · ${formatBytes(kernel.assetSize)}`}
                    </div>
                  </div>

                  <div className="flex shrink-0 items-center gap-2">
                    {kernel.installed && kernel.localDir && !current && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          updateSettings({
                            corePath: `${kernel.localDir}${isWindows ? "\\" : "/"}${isWindows ? "easytier-core.exe" : "easytier-core"}`,
                          })
                        }
                      >
                        使用
                      </Button>
                    )}
                    {kernel.downloadUrl && (
                      <Button
                        size="sm"
                        variant={current ? "ghost" : "primary"}
                        loading={downloading === kernel.tag}
                        disabled={!!downloading && downloading !== kernel.tag}
                        icon={<Download size={13} />}
                        onClick={() =>
                          installKernel(kernel.tag, kernel.downloadUrl as string)
                        }
                      >
                        {kernel.installed ? "重新下载" : "下载"}
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
              </div>
            </div>
          </>
        )}
      </Card>
        </>
      )}

      {isAndroid && <AndroidKernelCard />}

      <Card className="p-5">
        <div className="mb-3 flex items-center gap-2 text-[14px] font-medium text-body">
          <Rocket size={15} className="text-brand" />
          启动与常驻
        </div>

        <div className="divide-y divide-line/60">
          {!isAndroid && (
            <div className="flex items-center justify-between py-3">
              <div className="flex items-start gap-3">
                <ShieldCheck size={15} className="mt-0.5 text-dim" />
                <div>
                  <div className="text-[13px] text-body">管理员权限</div>
                  <div className="mt-0.5 text-[12px] text-muted">
                    创建虚拟网卡（TUN）需要管理员权限；Linux 通常需要 root 或 CAP_NET_ADMIN
                  </div>
                </div>
              </div>
              {elevated ? (
                <Badge tone="ok">已提权</Badge>
              ) : (
                <Button size="sm" variant="outline" onClick={relaunch}>
                  {isLinux ? "以 root 重启" : "以管理员重启"}
                </Button>
              )}
            </div>
          )}

          {!isAndroid && (
            <div className="flex items-center justify-between py-3">
              <div className="flex items-start gap-3">
                <Power size={15} className="mt-0.5 text-dim" />
                <div>
                  <div className="text-[13px] text-body">开机自启</div>
                  <div className="mt-0.5 text-[12px] text-muted">
                    登录系统桌面后自动启动 hppet 并驻留托盘
                  </div>
                </div>
              </div>
              <Switch checked={autostart} onChange={toggleAutostart} />
            </div>
          )}

          <div className="flex items-center justify-between py-3">
            <div className="flex items-start gap-3">
              <ShieldCheck size={15} className="mt-0.5 text-dim" />
              <div>
                <div className="text-[13px] text-body">启动后自动连接</div>
                <div className="mt-0.5 text-[12px] text-muted">
                  {isAndroid
                    ? "打开应用后自动连接上次使用的配置"
                    : "自动拉起上次使用的配置，无需手动点连接"}
                </div>
              </div>
            </div>
            <Switch
              checked={settings.autoConnect}
              onChange={(next) => updateSettings({ autoConnect: next })}
            />
          </div>

          {!isAndroid && (
            <div className="flex items-center justify-between py-3">
              <div className="flex items-start gap-3">
                <Info size={15} className="mt-0.5 text-dim" />
                <div>
                  <div className="text-[13px] text-body">关闭窗口后驻留托盘</div>
                  <div className="mt-0.5 text-[12px] text-muted">
                    点右上角关闭只会隐藏窗口，完全退出请用托盘菜单
                  </div>
                </div>
              </div>
              <Badge>固定开启</Badge>
            </div>
          )}
        </div>
      </Card>

      <Card className="px-4 py-3.5 md:px-5">
        <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between md:gap-4">
          <div className="flex min-w-0 items-center gap-3">
            <Palette size={15} className="shrink-0 text-brand" />
            <div className="min-w-0">
              <div className="text-[13px] text-body">外观主题</div>
              <div className="mt-0.5 text-[11.5px] leading-relaxed text-muted">
                跟随系统时会随系统的明暗模式自动切换
              </div>
            </div>
          </div>
          <div className="flex w-full shrink-0 rounded-lg border border-line bg-ink/50 p-0.5 md:w-auto">
            {(
              [
                { key: "system", label: "跟随系统" },
                { key: "dark", label: "深色" },
                { key: "light", label: "浅色" },
              ] as const
            ).map(({ key, label }) => (
              <button
                key={key}
                onClick={() => setTheme(key)}
                className={
                  theme === key
                    ? "flex-1 rounded-md bg-hover px-3 py-1 text-[12px] font-medium text-body md:flex-none"
                    : "flex-1 rounded-md px-3 py-1 text-[12px] text-muted hover:text-dim md:flex-none"
                }
              >
                {label}
              </button>
            ))}
          </div>
        </div>
      </Card>

      <Card className="px-4 py-3.5 md:px-5">
        <div className="flex items-center justify-between gap-4">
          <div className="flex min-w-0 items-center gap-3">
            <Info size={15} className="shrink-0 text-brand" />
            <div className="min-w-0">
              <div className="text-[13px] text-body">应用版本</div>
              <div className="mt-0.5 text-[11.5px] text-muted">
                当前版本，后续支持跨平台更新
              </div>
            </div>
          </div>
          <span className="shrink-0 rounded-md border border-line bg-hover-weak px-2 py-1 font-mono text-[12px] text-dim">
            {appVersion ? `v${appVersion}` : "读取中…"}
          </span>
        </div>
      </Card>

      <div className="px-1 pb-2 text-[11.5px] text-muted">
        hppet · Tauri 2 + React 19 · 内核 EasyTier（LGPL-3.0）
      </div>
    </div>
  );
}
