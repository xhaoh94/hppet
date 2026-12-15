import assert from "node:assert/strict";
import test from "node:test";
import vm from "node:vm";
import { buildProxyScript, suggestedNetwork, suggestedSubnets } from "../src/lib/proxyScript.ts";

const base = {
  id: "p123", networkName: "网络\"1", networkSecret: 'a"; throw Error(1); //\n密钥\u2028!',
  peers: [" tcp://example.org:11010 ", "tcp://example.org:11010"], hostname: "",
  useDhcp: false, ipv4: "10.42.9.12/20", encryptionAlgorithm: "aes-gcm",
  privateMode: true, disableEncryption: false, acceptDns: false,
  manualRoutes: ["192.168.20.0/24", "0.0.0.0/0", "::/0"],
  proxyNetworks: ["192.168.40.0/24"], extraArgs: "not-exported",
};
const options = { network: "10.42.0.0/20", subnets: suggestedSubnets(base), magicDns: true };
const compile = (profile, opts) => vm.runInNewContext(buildProxyScript(profile, opts) + "\nmain");

test("通用脚本保留自定义主机名，空主机名使用中性名称", () => {
  const script = buildProxyScript(base, options);
  assert.doesNotMatch(script, /flclash/i);
  assert.equal(compile(base, options)({}).proxies[0].hostname, "hppet-proxy");
  const named = compile({ ...base, hostname: "my-phone" }, options);
  assert.equal(named({}).proxies[0].hostname, "my-phone");
});

test("固定地址、远端子网、密钥转义、重复执行与订阅保留", () => {
  assert.equal(suggestedNetwork(base), "10.42.0.0/20");
  const config = { proxies: [{ name: "原节点" }], rules: ["MATCH,原节点"], dns: { "nameserver-policy": { "+.home": "system" } } };
  const main = compile(base, options);
  const result = main(main(config));
  assert.equal(result.proxies.length, 2);
  const node = result.proxies[1];
  assert.equal(node.type, "easytier");
  assert.equal(node.ipv4, base.ipv4);
  assert.equal(node["network-secret"], base.networkSecret);
  assert.equal(node.peers.length, 1);
  assert.equal(node.udp, true);
  assert.equal(result.rules.length, 4);
  assert.equal(result.rules.at(-1), "MATCH,原节点");
  assert.equal(result.rules[1], `IP-CIDR,10.42.0.0/20,${node.name},no-resolve`);
  assert.equal(result.rules[2], `IP-CIDR,192.168.20.0/24,${node.name},no-resolve`);
  assert.equal(result.dns["nameserver-policy"]["+.et.net"], `et://${node.name}`);
  assert.equal(result.dns["nameserver-policy"]["+.home"], "system");
  assert.doesNotMatch(JSON.stringify(result), /not-exported|192\.168\.40|0\.0\.0\.0\/0/);
});

test("DHCP 不能猜测虚拟网，关闭 Magic DNS 不碰原配置", () => {
  const profile = { ...base, useDhcp: true };
  assert.equal(suggestedNetwork(profile), "");
  assert.equal(suggestedNetwork(profile, "10.88.10.3/23"), "10.88.10.0/23");
  const main = compile(profile, { network: "10.88.10.3/23", subnets: "", magicDns: false });
  const out = main({});
  assert.equal(out.proxies[0].dhcp, true);
  assert.equal(out.proxies[0].ipv4, undefined);
  assert.equal(out.rules.length, 1);
  assert.equal(out.dns, undefined);
  assert.throws(() => main({ proxies: [{ name: out.proxies[0].name, type: "direct" }] }), /冲突/);
});

test("拒绝缺少入口、错误网段及默认路由", () => {
  assert.throws(() => buildProxyScript({ ...base, peers: [] }, options), /入口/);
  for (const network of ["", "0.0.0.0/0", "10.0.0.256/24", "::/0", "10.10.0.1", "10.42.0.0/20,DIRECT"]) {
    assert.throws(() => buildProxyScript(base, { ...options, network }));
  }
  assert.throws(() => buildProxyScript(base, { ...options, subnets: "0.0.0.0/0" }));
});
