import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { Copy, Download, FileCode2, X } from "lucide-react";
import { api, type Profile } from "../lib/api";
import { buildProxyScript, suggestedNetwork, suggestedSubnets } from "../lib/proxyScript";
import { registerBackHandler } from "../lib/mobileGestures";
import { isAndroid } from "../lib/utils";
import { useApp } from "../store/useApp";
import { Button, Card, Field, Input, Switch, Textarea } from "./ui";

export function ProxyScriptExport({ profile }: { profile: Profile }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        aria-label="导出脚本"
        title="导出脚本"
        onClick={() => setOpen(true)}
        className="grid h-8 w-8 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-hover hover:text-body"
      >
        <FileCode2 size={15} />
      </button>
      {open && createPortal(
        <ExportDialog profile={profile} close={() => setOpen(false)} />,
        document.body,
      )}
    </>
  );
}

function ExportDialog({ profile, close }: { profile: Profile; close: () => void }) {
  const [network, setNetwork] = useState(() => {
    const { status, peers } = useApp.getState();
    const activeCidr = status.running && status.profileId === profile.id
      ? status.vpnIpv4 || peers.find((p) => p.cost === "Local")?.cidr
      : undefined;
    return suggestedNetwork(profile, activeCidr);
  });
  const [subnets, setSubnets] = useState(() => suggestedSubnets(profile));
  const [magicDns, setMagicDns] = useState(profile.acceptDns);
  const [preview, setPreview] = useState(false);
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  useEffect(() => registerBackHandler(() => {
    if (!pending) close();
    return true;
  }), [close, pending]);
  useEffect(() => { setMessage(""); }, [network, subnets, magicDns]);

  let script = "";
  let error = "";
  try {
    script = buildProxyScript(profile, { network, subnets, magicDns });
  } catch (err) {
    error = err instanceof Error ? err.message : String(err);
  }

  const output = async (copy: boolean) => {
    if (!script || pending) return;
    setPending(true);
    setMessage("");
    try {
      if (copy && !isAndroid) {
        await navigator.clipboard.writeText(script);
      } else if (!(await api.exportProxyScript(script, copy))) {
        return; // 取消系统保存对话框
      }
      setMessage(copy ? "已复制，请在代理软件的脚本编辑器中粘贴" : "已保存 .js 脚本");
    } catch (err) {
      setMessage(String(err));
    } finally {
      setPending(false);
    }
  };

  return (
    <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/70 p-3">
      <Card className="flex max-h-[88dvh] w-full max-w-lg flex-col gap-3 p-4">
        <div className="flex items-center gap-2">
          <FileCode2 size={17} className="text-brand" />
          <h2 className="flex-1 text-[15px] font-medium text-body">导出代理脚本</h2>
          <Button size="sm" variant="ghost" aria-label="关闭" onClick={close} disabled={pending}><X size={16} /></Button>
        </div>
        <div className="flex min-h-0 flex-col gap-3 overflow-y-auto text-[12.5px] leading-relaxed text-muted">
          <div className="break-all">{profile.networkName} · {profile.useDhcp ? "DHCP" : profile.ipv4}</div>
          <Field label="虚拟网段">
            <Input value={network} disabled={!profile.useDhcp} placeholder="例如 10.126.126.0/24" onChange={(e) => setNetwork(e.target.value)} />
          </Field>
          <Field label="远端子网" hint="可选，每行一个 IPv4 网段">
            <Textarea rows={2} value={subnets} placeholder="例如 192.168.50.0/24" onChange={(e) => setSubnets(e.target.value)} />
          </Field>
          <div className="flex items-center justify-between text-body">
            Magic DNS（*.et.net）<Switch checked={magicDns} onChange={setMagicDns} />
          </div>
          <ol className="list-decimal space-y-1.5 pl-5">
            <li>代理软件需支持 EasyTier 出站。</li>
            <li>需要关闭「绕过私有路由地址」或为虚拟网段添加例外。</li>
            <li>需要访问组网才会建立起组网</li>
          </ol>          
          {script && <button type="button" className="text-left text-brand" onClick={() => setPreview(!preview)}>
            {preview ? "隐藏脚本" : "预览脚本（显示密钥）"}
          </button>}
          {preview && script && <pre className="max-h-48 shrink-0 select-text overflow-auto rounded-lg bg-ink/60 p-3 text-[11px]">{script}</pre>}
        </div>
        {(error || message) && <div role="status" className={`text-[12.5px] ${error ? "text-danger" : "text-body"}`}>{error || message}</div>}
        <div className="grid grid-cols-2 gap-2">
          <Button icon={<Download size={14} />} disabled={!script || pending} onClick={() => output(false)}>保存文件</Button>
          <Button variant="primary" icon={<Copy size={14} />} disabled={!script || pending} onClick={() => output(true)}>复制脚本</Button>
        </div>
      </Card>
    </div>
  );
}
