import { useEffect, useMemo, useState } from "react";
import { open } from "@tauri-apps/plugin-dialog";
import { revealItemInDir } from "@tauri-apps/plugin-opener";
import {
  ChevronDown,
  Cpu,
  Download,
  EyeOff,
  FolderOpen,
  FolderSearch,
  Info,
  Paintbrush,
  Palette,
  Power,
  RefreshCw,
  Rocket,
  RotateCcw,
  ShieldCheck,
  Trash2,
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
import { ACCENT_PRESETS } from "../lib/accent";
import { cn, formatBytes, formatDate, isAndroid, isLinux, isWindows } from "../lib/utils";
import { useApp } from "../store/useApp";

function VpnServiceCard() {
  const service = useApp((s) => s.vpnService);
  const loading = useApp((s) => s.vpnServiceLoading);
  const refresh = useApp((s) => s.refreshVpnService);
  const install = useApp((s) => s.installVpnService);
  const uninstall = useApp((s) => s.uninstallVpnService);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return (
    <Card className="p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2.5">
          <ShieldCheck size={17} className="shrink-0 text-brand" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 text-[13.5px] font-medium text-body">
              <span>VPN 服务组件</span>
              <Badge tone={service.error ? "danger" : service.installed ? "ok" : "neutral"}>
                {service.error ? "不可用" : service.installed ? "已安装" : "未安装"}
              </Badge>
              {service.running && <Badge tone="brand">运行中</Badge>}
            </div>
          </div>
        </div>
      </div>

      <div className="mt-3 flex flex-wrap gap-2">
        <Button
          size="sm"
          loading={loading}
          disabled={loading}
          icon={<Download size={13} />}
          onClick={() => void install()}
        >
          {service.installed ? "重装服务组件" : "安装服务组件"}
        </Button>
        <Button
          size="sm"
          variant="danger"
          disabled={!service.installed || loading}
          icon={<Trash2 size={13} />}
          onClick={() => void uninstall()}
        >
          卸载服务组件
        </Button>
      </div>

      {service.error && (
        <div className="mt-2 text-[11.5px] leading-relaxed text-danger">
          {service.error}
        </div>
      )}
    </Card>
  );
}

function AndroidKernelCard() {
  const settings = useApp((s) => s.settings);
  const kernels = useApp((s) => s.androidKernels);
  const loading = useApp((s) => s.androidKernelsLoading);
  const downloading = useApp((s) => s.androidDownloading);
  const loadKernels = useApp((s) => s.loadAndroidKernels);
  const installKernel = useApp((s) => s.installAndroidKernel);
  const useKernel = useApp((s) => s.useAndroidKernel);
  const removeKernel = useApp((s) => s.deleteAndroidKernel);
  const [open, setOpen] = useState(false);
  const [channel, setChannel] = useState<"stable" | "preview">("stable");

  const filtered = useMemo(
    () => kernels.filter((kernel) => kernel.channel === channel),
    [kernels, channel],
  );

  const currentLabel = settings.androidKernelVersion || "未选择";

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
        className="flex w-full items-center justify-between gap-3 px-4 py-2.5 text-left transition-colors hover:bg-hover-weak md:px-5"
      >
        <div className="flex min-w-0 items-center gap-2.5">
          <Cpu size={15} className="shrink-0 text-brand" />
          <div className="flex items-center gap-2 text-[13.5px] font-medium text-body">
            <span>内核版本</span>
            <Badge tone="brand">{currentLabel}</Badge>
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
              icon={
                <RefreshCw size={13} className={loading ? "animate-spin" : ""} />
              }
              onClick={loadKernels}
            />
          </div>

          <div className="divide-y divide-line/50 border-t border-line/70">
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

            {!loading && kernels.length > 0 && filtered.length === 0 && (
              <div className="px-4 py-8 text-center text-[12.5px] text-muted">
                {channel === "stable" ? "暂无稳定版内核" : "暂无预览版内核"}
              </div>
            )}

            {filtered.map((kernel) => {
              const current = kernel.current;
              const busy = downloading === kernel.version;
              return (
                <div
                  key={kernel.tag}
                  className="flex items-center justify-between gap-3 px-4 py-2 md:px-5"
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-[13px] text-body">
                        {kernel.version}
                      </span>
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
                    ) : (
                      <Button
                        size="sm"
                        variant="outline"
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
                        重新下载
                      </Button>
                    )}
                    {kernel.installed && !current && (
                      <Button
                        size="sm"
                        variant="ghost"
                        title={`删除 ${kernel.version}`}
                        icon={<Trash2 size={13} />}
                        onClick={() => {
                          if (
                            !window.confirm(
                              `删除内核 ${kernel.version}？之后可以重新下载`,
                            )
                          )
                            return;
                          void removeKernel(kernel.version);
                        }}
                      />
                    )}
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

function AppUpdateCard() {
  const appVersion = useApp((s) => s.appVersion);
  const stage = useApp((s) => s.updateStage);
  const info = useApp((s) => s.updateInfo);
  const progress = useApp((s) => s.updateProgress);
  const error = useApp((s) => s.updateError);
  const check = useApp((s) => s.checkAppUpdate);
  const download = useApp((s) => s.downloadAppUpdate);
  const install = useApp((s) => s.installAppUpdate);
  const permission = useApp((s) => s.requestUpdatePermission);
  const restart = useApp((s) => s.restartApp);

  const action = (() => {
    switch (stage) {
      case "checking":
        return { label: "检查中", loading: true, disabled: true, onClick: () => {} };
      case "available":
        return {
          label: `更新到 ${info?.version ?? "新版本"}`,
          primary: true,
          onClick: () => void download(),
        };
      case "downloading":
        return {
          label: progress >= 0 ? `下载中 ${progress}%` : "后台下载中",
          disabled: true,
          onClick: () => {},
        };
      case "downloaded":
        return { label: "安装更新", primary: true, onClick: () => void install() };
      case "permission":
        return { label: "去授权", primary: true, onClick: () => void permission() };
      case "installed":
        return { label: "重启应用", primary: true, onClick: () => void restart() };
      case "installing":
        return { label: "正在安装", loading: true, disabled: true, onClick: () => {} };
      default:
        return { label: "检查更新", onClick: () => void check(true) };
    }
  })();

  const status =
    stage === "available" && info
      ? `新版本 ${info.version} 已发布`
      : stage === "downloading"
        ? "正在后台下载，可暂时离开此页面"
        : stage === "installed"
          ? "安装完成，重启应用后生效"
          : stage === "downloaded"
            ? isAndroid
              ? "更新包已下载，安装时会打开系统安装器"
              : "更新包已下载，点击「安装更新」替换当前 AppImage"
          : stage === "permission"
            ? "需要允许 hppet 安装未知应用"
            : stage === "error"
              ? error
              : stage === "up-to-date"
                ? "已是最新版本"
                : "";

  return (
    <Card className="px-4 py-2.5 md:px-5">
      <div className="flex items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2 text-[13px] text-body">
          <Info size={15} className="shrink-0 text-brand" />
          应用版本
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span className="rounded-md border border-line bg-hover-weak px-2 py-1 font-mono text-[12px] text-dim">
            {appVersion ? `v${appVersion}` : "读取中…"}
          </span>
          <Button
            size="sm"
            variant={action.primary ? "primary" : "outline"}
            loading={action.loading}
            disabled={action.disabled}
            onClick={action.onClick}
          >
            {action.label}
          </Button>
        </div>
      </div>
      {(status || stage === "downloading") && (
        <div className="mt-2 space-y-1.5">
          {stage === "downloading" && progress >= 0 && (
            <div className="h-1 overflow-hidden rounded-full bg-hover">
              <div
                className="h-full rounded-full bg-brand transition-all duration-300"
                style={{ width: `${Math.min(100, Math.max(0, progress))}%` }}
              />
            </div>
          )}
          {status && (
            <div
              className={cn(
                "text-[11.5px] leading-relaxed",
                stage === "error"
                  ? "text-danger"
                  : stage === "permission"
                    ? "text-warn"
                    : "text-muted",
              )}
            >
              {status}
            </div>
          )}
        </div>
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
  const deleteKernel = useApp((s) => s.deleteKernel);
  const setKernelDir = useApp((s) => s.setKernelDir);
  const resetKernelDir = useApp((s) => s.resetKernelDir);
  const notify = useApp((s) => s.notify);
  const vpnRunning = useApp((s) => s.status.running);
  const corePrepared =
    isLinux &&
    settings.corePath
      .split(String.fromCharCode(92))
      .join("/")
      .includes("/usr/local/lib/hppet/engines/");

  const [channel, setChannel] = useState<"stable" | "preview">("stable");
  const [kernelOpen, setKernelOpen] = useState(false);
  const theme = useApp((s) => s.theme);
  const setTheme = useApp((s) => s.setTheme);
  const accent = useApp((s) => s.accent);
  const setAccent = useApp((s) => s.setAccent);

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

  const pickEnginesDir = async () => {
    if (vpnRunning) {
      notify("err", "组网运行中，请先断开连接再更换内核目录");
      return;
    }
    try {
      const picked = await open({ multiple: false, directory: true });
      if (typeof picked === "string") {
        await setKernelDir(picked);
      }
    } catch (err) {
      notify("err", String(err));
    }
  };

  return (
    <div className="space-y-3">
      <PageHeader title="设置" />

      {!isAndroid && (
        <>
      <Card className="p-4">
        <div className="flex items-center gap-2">
          <Cpu size={15} className="text-brand" />
          <span className="text-[14px] font-medium text-body">Easytier 内核</span>
          {settings.corePath ? (
            <Badge tone="ok">已就绪</Badge>
          ) : (
            <Badge tone="warn">未选择</Badge>
          )}
        </div>

        <div className="mt-3 space-y-2.5">
          <div>
            <div className="mb-1 text-[11.5px] text-muted">内核程序</div>
            <div className="flex gap-2">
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
          </div>

          <div>
            <div className="mb-1 flex items-center gap-1.5 text-[11.5px] text-muted">
              <span>下载目录</span>
              <span className="text-[11px] text-muted/70">
                切换时会迁移已下载的内核
                {isLinux ? "，首次连接需重新授权" : ""}
              </span>
            </div>
            <div className="flex gap-2">
              <Input
                readOnly
                value={settings.enginesDir}
                placeholder="默认使用应用数据目录下的 engines"
                className="h-9 font-mono text-[12px]"
              />
              <Button icon={<FolderOpen size={14} />} onClick={pickEnginesDir}>
                选择
              </Button>
              {settings.enginesDirCustom && (
                <Button
                  icon={<RotateCcw size={14} />}
                  onClick={() => {
                    if (vpnRunning) {
                      notify("err", "组网运行中，请先断开连接再重置内核目录");
                      return;
                    }
                    void resetKernelDir();
                  }}
                  title="恢复到应用数据目录下的 engines"
                >
                  重置
                </Button>
              )}
              {settings.enginesDir && (
                <Button
                  icon={<FolderSearch size={14} />}
                  onClick={() =>
                    revealItemInDir(settings.enginesDir).catch((err) =>
                      notify("err", String(err)),
                    )
                  }
                >
                  打开
                </Button>
              )}
            </div>
          </div>
        </div>
      </Card>

      <Card className="overflow-hidden">
        <button
          onClick={() => {
            const next = !kernelOpen;
            setKernelOpen(next);
            if (next && kernels.length === 0) loadKernels();
          }}
          className="flex w-full items-center justify-between gap-3 px-5 py-2.5 text-left transition-colors hover:bg-hover-weak"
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
                  className="flex items-center justify-between gap-3 px-5 py-2 transition-colors hover:bg-hover-weak"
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
                    {kernel.installed && !current && (
                      <Button
                        size="sm"
                        variant="ghost"
                        title={`删除 ${kernel.tag}`}
                        icon={<Trash2 size={13} />}
                        onClick={() => {
                          if (
                            !window.confirm(
                              `删除内核 ${kernel.tag}？之后可以重新下载`,
                            )
                          )
                            return;
                          void deleteKernel(kernel.tag);
                        }}
                      />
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
      {isAndroid && <VpnServiceCard />}

      <Card className="p-4 pb-0">
        <div className="mb-2 flex items-center gap-2 text-[13.5px] font-medium text-body">
          <Rocket size={15} className="text-brand" />
          启动与常驻
        </div>

        <div className="divide-y divide-line/60">
          {!isAndroid && (
            <div className="flex items-center justify-between py-2">
              <div className="flex items-center gap-3">
                <ShieldCheck size={15} className="shrink-0 text-dim" />
                <div className="text-[13px] text-body">
                  {isLinux ? "内核 TUN 权限" : "管理员权限"}
                </div>
              </div>
              {elevated ? (
                <Badge tone="ok">已提权</Badge>
              ) : isLinux ? (
                corePrepared ? (
                  <Badge tone="ok">已免密</Badge>
                ) : (
                  <Badge tone="neutral">首次连接授权</Badge>
                )
              ) : (
                <Button size="sm" variant="outline" onClick={relaunch}>
                  以管理员重启
                </Button>
              )}
            </div>
          )}

          {!isAndroid && (
            <>
              <div className="flex items-center justify-between py-2">
                <div className="flex items-center gap-3">
                  <Power size={15} className="shrink-0 text-dim" />
                  <div className="text-[13px] text-body">开机自启</div>
                </div>
                <Switch checked={autostart} onChange={toggleAutostart} />
              </div>

              <div className="flex items-center justify-between py-2">
                <div className="flex items-center gap-3">
                  <EyeOff size={15} className="shrink-0 text-dim" />
                  <div>
                    <div className="text-[13px] text-body">静默启动</div>
                    <div className="text-[11px] text-muted">
                      开机自启时不显示主窗口，只驻留托盘
                    </div>
                  </div>
                </div>
                <Switch
                  checked={settings.silentStart}
                  onChange={(next) => updateSettings({ silentStart: next })}
                />
              </div>
            </>
          )}

          <div className="flex items-center justify-between py-2">
            <div className="flex items-center gap-3">
              <ShieldCheck size={15} className="shrink-0 text-dim" />
              <div className="text-[13px] text-body">启动后自动连接</div>
            </div>
            <Switch
              checked={settings.autoConnect}
              onChange={(next) => updateSettings({ autoConnect: next })}
            />
          </div>

          {isAndroid && (
            <div className="flex items-center justify-between py-2">
              <div className="flex items-center gap-3">
                <Power size={15} className="shrink-0 text-dim" />
                <div className="text-[13px] text-body">服务随应用退出</div>
              </div>
              <Switch
                checked={settings.vpnFollowAppExit}
                onChange={(next) => updateSettings({ vpnFollowAppExit: next })}
              />
            </div>
          )}

          {!isAndroid && (
            <div className="flex items-center justify-between py-2">
              <div className="flex items-center gap-3">
                <Info size={15} className="shrink-0 text-dim" />
                <div className="text-[13px] text-body">关闭窗口后驻留托盘</div>
              </div>
              <Switch
                checked={settings.minimizeToTray}
                onChange={(next) => updateSettings({ minimizeToTray: next })}
              />
            </div>
          )}
        </div>
      </Card>

      <Card className="divide-y divide-line/60 px-4 md:px-5">
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-2.5">
          <div className="flex items-center gap-2 text-[13px] text-body">
            <Palette size={15} className="shrink-0 text-brand" />
            外观主题
          </div>
          <div className="flex shrink-0 rounded-lg border border-line bg-ink/50 p-0.5">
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
                    ? "rounded-md bg-hover px-2.5 py-1 text-[12px] font-medium text-body"
                    : "rounded-md px-2.5 py-1 text-[12px] text-muted hover:text-dim"
                }
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-2.5">
          <div className="flex items-center gap-2 text-[13px] text-body">
            <Paintbrush size={15} className="shrink-0 text-brand" />
            主题颜色
          </div>
          <div className="flex items-center gap-2">
            <div className="flex items-center gap-1.5">
              {ACCENT_PRESETS.map((preset) => {
                const active =
                  (accent ?? "#06b6d4").toLowerCase() === preset.color;
                return (
                  <button
                    key={preset.color}
                    type="button"
                    title={preset.name}
                    aria-label={`主题颜色：${preset.name}`}
                    data-active={active}
                    onClick={() => setAccent(preset.color)}
                    className="accent-swatch h-5 w-5 rounded-full border border-line"
                    style={{ backgroundColor: preset.color }}
                  />
                );
              })}
            </div>
            <label
              className="relative grid h-5 w-5 cursor-pointer place-items-center overflow-hidden rounded-full border border-line"
              title="自定义颜色"
            >
              <span
                className="h-full w-full"
                style={{
                  background:
                    accent ??
                    "conic-gradient(from 0deg, #f43f5e, #f59e0b, #10b981, #06b6d4, #3b82f6, #8b5cf6, #f43f5e)",
                }}
              />
              <input
                type="color"
                value={accent ?? "#06b6d4"}
                onChange={(event) => setAccent(event.target.value)}
                aria-label="自定义主题颜色"
                className="absolute inset-0 cursor-pointer opacity-0"
              />
            </label>
            {accent && (
              <button
                type="button"
                onClick={() => setAccent(null)}
                className="rounded-md px-1.5 py-0.5 text-[11.5px] text-muted transition-colors hover:bg-hover hover:text-body"
              >
                默认
              </button>
            )}
          </div>
        </div>
      </Card>

      <AppUpdateCard />

      <div className="px-1 pb-2 text-[11.5px] text-muted">
        hppet · Tauri 2 + React 19 · 内核 EasyTier（LGPL-3.0）
      </div>
    </div>
  );
}
