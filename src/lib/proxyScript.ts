import type { Profile } from "./api";

/** EasyTier 的虚拟网只支持 IPv4；无前缀时和 Android TUN 一样使用 /24。 */
function address(value: string, requirePrefix: boolean) {
  const [ip, mask, extra] = value.trim().split("/");
  const parts = ip.split(".");
  const prefix = mask ?? (requirePrefix ? "" : "24");
  if (extra !== undefined || parts.length !== 4 ||
      parts.some((p) => !/^(0|[1-9]\d{0,2})$/.test(p) || Number(p) > 255) ||
      !/^(?:[1-9]|[12]\d|3[0-2])$/.test(prefix)) {
    throw new Error("请输入有效的 IPv4 网段（如 10.126.126.0/24），不支持默认路由或 IPv6");
  }
  const bits = Number(prefix);
  const raw = parts.reduce((n, p) => (n << 8) | Number(p), 0);
  const base = raw & (-1 << (32 - bits));
  const network = [24, 16, 8, 0].map((shift) => (base >>> shift) & 255).join(".");
  return { host: `${ip}/${prefix}`, network: `${network}/${prefix}` };
}

export function suggestedNetwork(profile: Profile, activeCidr?: string) {
  const value = profile.useDhcp ? activeCidr : profile.ipv4;
  if (!value) return "";
  try { return address(value, false).network; } catch { return ""; }
}

export function suggestedSubnets(profile: Profile) {
  // proxyNetworks 发布的是本地 LAN，不是应通过代理访问的远端子网。
  return profile.manualRoutes.map((s) => s.trim())
    .filter((s) => s && !s.includes(":") && !s.endsWith("/0")).join("\n");
}

export interface ScriptOptions {
  network: string;
  subnets: string;
  magicDns: boolean;
}

function literal(value: unknown) {
  return JSON.stringify(value, null, 2).replace(/\u2028/g, "\\u2028").replace(/\u2029/g, "\\u2029");
}

export function buildProxyScript(profile: Profile, options: ScriptOptions) {
  if (!profile.networkName.trim()) throw new Error("请先填写网络名称");
  const peers = [...new Set(profile.peers.map((p) => p.trim()).filter(Boolean))];
  if (!peers.length) throw new Error("请先在组网配置中添加入口节点");
  for (const peer of peers) {
    if (!/^(tcp|udp|ws|wss):\/\/[^\s/?#]+/i.test(peer)) {
      throw new Error("入口节点需要使用 tcp://、udp://、ws:// 或 wss:// 地址");
    }
  }
  if (!options.network.trim()) throw new Error("请填写实际虚拟网段，不能从 DHCP 配置猜测网段");
  const network = address(options.network, true).network;
  const fixed = profile.useDhcp ? undefined : address(profile.ipv4, false);
  if (fixed && fixed.network !== network) throw new Error(`固定虚拟 IP 所在网段为 ${fixed.network}`);
  const routes = new Set([network]);
  for (const line of options.subnets.split("\n")) {
    if (line.trim()) routes.add(address(line, true).network);
  }

  // 名称也用于 Mihomo 的规则和 et:// URL，不能直接拼入用户输入的配置名。
  const id = profile.id.replace(/[^A-Za-z0-9_-]/g, "").slice(-32).toLowerCase();
  const name = `hppet-et-${id || "local"}`;
  const proxy = {
    name, type: "easytier", "instance-name": name,
    "network-name": profile.networkName.trim(), "network-secret": profile.networkSecret.trim(),
    hostname: profile.hostname.trim() || "hppet-proxy",
    peers, dhcp: profile.useDhcp, ipv4: fixed?.host, udp: true,
    "no-listener": true,
    "enable-encryption": !profile.disableEncryption,
    "encryption-algorithm": profile.encryptionAlgorithm.trim() || undefined,
    "private-mode": profile.privateMode, "latency-first": profile.latencyFirst,
    "disable-p2p": profile.disableP2p, "enable-kcp-proxy": profile.enableKcpProxy,
    "disable-kcp-input": profile.disableKcpInput, "enable-quic-proxy": profile.enableQuicProxy,
    "disable-quic-input": profile.disableQuicInput, "accept-dns": options.magicDns,
  };
  const rules = [...routes].map((cidr) => `IP-CIDR,${cidr},${name},no-resolve`);
  if (options.magicDns) rules.unshift(`DOMAIN-SUFFIX,et.net,${name}`);
  // 只序列化白名单字段，脚本的可执行部分不插入任何未经转义的配置文本。
  return `// hppet · EasyTier 代理扩展脚本。含网络密钥，请勿上传或公开分享。
function main(config) {
  const node = ${literal(proxy).replace(/\n/g, "\n  ")};
  const routes = ${literal(rules).replace(/\n/g, "\n  ")};
  const proxies = config.proxies || [];
  const matches = p => p.name === node.name;
  const ours = p => matches(p) && p.type === 'easytier' && p['instance-name'] === node.name;
  if (proxies.some(p => matches(p) && !ours(p)) || (config['proxy-groups'] || []).some(matches)) {
    throw new Error('hppet 出站名称与原配置冲突');
  }
  config.proxies = proxies.filter(p => !ours(p)).concat(node);
  config.rules = routes.concat((config.rules || []).filter(r => !routes.includes(r)));${options.magicDns ? `
  const dns = config.dns || (config.dns = {});
  const policy = dns['nameserver-policy'] || (dns['nameserver-policy'] = {});
  const resolver = 'et://' + node.name;
  if (policy['+.et.net'] && policy['+.et.net'] !== resolver) {
    throw new Error('原配置已指定 et.net 的 DNS，请先检查冲突');
  }
  dns.enable = true;
  policy['+.et.net'] = resolver;` : ""}
  return config;
}
`;
}
