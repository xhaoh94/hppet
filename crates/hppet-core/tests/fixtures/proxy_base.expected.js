// hppet · EasyTier 代理扩展脚本。含网络密钥，请勿上传或公开分享。
function main(config) {
  const node = {
    "name": "hppet-et-p123",
    "type": "easytier",
    "instance-name": "hppet-et-p123",
    "network-name": "网络\"1",
    "network-secret": "a\"; throw Error(1); //\n密钥\u2028!",
    "hostname": "hppet-proxy",
    "peers": [
      "tcp://example.org:11010"
    ],
    "dhcp": false,
    "ipv4": "10.42.9.12/20",
    "udp": true,
    "no-listener": true,
    "enable-encryption": true,
    "encryption-algorithm": "aes-gcm",
    "private-mode": true,
    "latency-first": false,
    "disable-p2p": false,
    "enable-kcp-proxy": false,
    "disable-kcp-input": false,
    "enable-quic-proxy": false,
    "disable-quic-input": false,
    "accept-dns": true
  };
  const routes = [
    "DOMAIN-SUFFIX,et.net,hppet-et-p123",
    "IP-CIDR,10.42.0.0/20,hppet-et-p123,no-resolve",
    "IP-CIDR,192.168.20.0/24,hppet-et-p123,no-resolve"
  ];
  const proxies = config.proxies || [];
  const matches = p => p.name === node.name;
  const ours = p => matches(p) && p.type === 'easytier' && p['instance-name'] === node.name;
  if (proxies.some(p => matches(p) && !ours(p)) || (config['proxy-groups'] || []).some(matches)) {
    throw new Error('hppet 出站名称与原配置冲突');
  }
  config.proxies = proxies.filter(p => !ours(p)).concat(node);
  config.rules = routes.concat((config.rules || []).filter(r => !routes.includes(r)));
  const dns = config.dns || (config.dns = {});
  const policy = dns['nameserver-policy'] || (dns['nameserver-policy'] = {});
  const resolver = 'et://' + node.name;
  if (policy['+.et.net'] && policy['+.et.net'] !== resolver) {
    throw new Error('原配置已指定 et.net 的 DNS，请先检查冲突');
  }
  dns.enable = true;
  policy['+.et.net'] = resolver;
  return config;
}
