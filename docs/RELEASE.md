# hppet 发布流程

本文说明如何通过 GitHub Actions 构建 **Windows / Linux / Android** 三个平台的发布产物，以及如何手动创建 GitHub Release。

## 0.1 自动发布（推荐，0.1.5 起）

`Build All Platforms` 现在支持直接发布，**本地不需要下载任何构建产物**：

1. 同步版本号并推送（见 1.1）
2. `gh workflow run build-all.yml -f signed=true -f release=true -f draft=true -f version=x.y.z`
3. 构建完成后，每个平台 job 会把产物重命名并直接上传到 `app-vx.y.z` Release；
   `summary` job 会从 Release 取回 `.sig`，生成 `latest.json` 上传到同一 Release
4. 核对 Release 资产无误后：`gh release edit app-vx.y.z --draft=false`

`draft=false` 时 workflow 会直接发布 Release（不经过草稿）。客户端桌面更新优先读取
`https://github.com/xhaoh94/hppet/releases/latest/download/latest.json`（Release 资产），
raw main 分支的 `updates/latest.json` 仅作为旧版本的备用端点。

补发历史版本可以使用独立的 `Publish Release` workflow（输入构建 run id 与版本号）。

## 0. 发布原则

- GitHub Actions 的 `Build All Platforms` workflow **只构建并上传 artifact**，不会自动创建 Release。
- 只有维护者明确确认后才能执行本文第 5 步创建 Release。
- 不通过 `push` 或 tag 自动发布；所有发布从 `workflow_dispatch` 手动开始。
- 项目版本号、Android `versionCode` 和签名密钥必须一次性确认，避免覆盖安装失败。

## 1. 发布前准备

### 1.1 同步版本号

发布版本使用 `x.y.z`（例如 `0.1.0`），以下文件必须一致：

- `package.json`
- `package-lock.json`（顶层 `version` 字段）
- `src-tauri/Cargo.toml`
- `src-tauri/Cargo.lock`（`hppet` 包版本）
- `src-tauri/tauri.conf.json`

修改后运行一次：

```bash
cargo check --manifest-path src-tauri/Cargo.toml
npm run build
```

> **0.1.1 教训**：首次触发 CI 时 `validate` job 失败，就是因为只改了 `package.json` / `Cargo.toml` / `Cargo.lock`，漏了 `package-lock.json` 顶层 `version`。五个文件一个都不能少。

`src-tauri/gen/android/app/tauri.properties` 不需要手工修改，也不需要提交（它在 `.gitignore` 中）：`tauri android build` 会从 `tauri.conf.json` 重新生成，`versionCode` 随版本号自动递增（0.1.0 → 1000，0.1.1 → 1001）。发布前用 `aapt dump badging <apk>` 确认最终 APK 的 versionCode/versionName 即可。

### 1.2 配置 GitHub Actions Secrets

进入 GitHub 仓库：

```text
Settings → Secrets and variables → Actions → New repository secret
```

#### 桌面端 Tauri updater 签名

| Secret | 内容 |
|---|---|
| `TAURI_SIGNING_PRIVATE_KEY` | `~/.tauri/hppet-updater.key` 的完整内容 |
| `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` | 生成密钥时设置的密码；没有密码则留空 |

如果还没有密钥，先生成并妥善备份；生成后需要把公钥同步到 `src-tauri/tauri.conf.json` 的 `plugins.updater.pubkey`：

```bash
npx tauri signer generate -w ~/.tauri/hppet-updater.key
```

私钥绝不能提交到仓库。

#### Android release keystore

| Secret | 内容 |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | release keystore 的 Base64 字符串 |
| `ANDROID_STORE_PASSWORD` | keystore 密码 |
| `ANDROID_KEY_ALIAS` | key alias |
| `ANDROID_KEY_PASSWORD` | key 密码 |

keystore 只保存在本地或密码管理器，不要提交。还没有 release keystore 时，可以先生成一个并备份：

```bash
keytool -genkeypair -v \
  -keystore hppet-release.keystore \
  -alias hppet -keyalg RSA -keysize 2048 -validity 10000
```

Base64 可用以下方式生成（Git Bash / Linux）：

```bash
base64 -w0 hppet-release.keystore
```

Windows PowerShell：

```powershell
[Convert]::ToBase64String([IO.File]::ReadAllBytes("hppet-release.keystore")) |
  Set-Clipboard
```

正式发布必须始终使用同一个 Android keystore；更换签名后，旧版本无法覆盖安装。

## 2. 触发构建

打开：

```text
Actions → Build All Platforms → Run workflow
```

参数：

- `signed`：正式发布必须选择 **true**
- `version`：可选，填写本次版本号用于校验；留空则使用仓库当前版本

也可以使用 `gh`：

```bash
gh workflow run build-all.yml -f signed=true -f version=0.1.0
gh run list --workflow=build-all.yml
gh run watch <run-id>
```

构建任务：

| Job | 内容 |
|---|---|
| `validate` | 检查各文件版本一致 |
| `windows` | Windows x64 NSIS 安装包 |
| `linux` | Linux x64 `.deb` + `.AppImage` |
| `android` | Android arm64-v8a + x86_64 APK |
| `summary` | 汇总提示，不创建 Release |

`artifact` 默认保留 14 天，正式发布前请及时下载。

构建成功（`gh run view <run-id>` 全部 ✓）后进入第 3 步。

### 3.0 实战经验（0.1.1 发布验证）

本机到 GitHub 的网络不稳定，`git push`、`gh run download`、直连下载都可能 TLS 超时，**所有网络操作都要带重试**：

```bash
# git push 重试直到成功
for i in $(seq 1 8); do git push && break; sleep 10; done
```

`gh run download` 对 233MB 的 Linux artifact 经常超时（300 秒都下不完）。可靠替代方案是 API 直链下载：

```bash
# 1. 列出 artifact 并拿直链（302 重定向到 Azure Blob）
RUN_ID=<run-id>
gh api "repos/xhaoh94/hppet/actions/runs/$RUN_ID/artifacts" \
  --jq '.artifacts[] | "\(.name) \(.size_in_bytes)"'

TOKEN=$(gh auth token)
gh api "repos/xhaoh94/hppet/actions/runs/$RUN_ID/artifacts" \
  --jq '.artifacts[] | select(.name=="hppet-linux-x64") | .archive_download_url' > /tmp/linux_url.txt

# 2. 小 artifact（Windows/Android）单连接下载即可
curl -sL --retry 5 --max-time 600 \
  -H "Authorization: Bearer $TOKEN" -o android.zip "$(cat /tmp/android_url.txt)"
unzip -o -q android.zip -d hppet-android

# 3. 大 artifact（Linux）单连接只有 ~36KB/s，用 Range 分段并行下载
LOC=$(curl -s -o /dev/null -D - -H "Authorization: Bearer $TOKEN" \
  -H "Range: bytes=0-0" "$(cat /tmp/linux_url.txt)" \
  | grep -i '^Location:' | sed 's/[Ll]ocation: //' | tr -d '\r')
TOTAL=<artifact 大小，如 233799771>
CHUNK=$(( (TOTAL + 7) / 8 ))
for i in 0 1 2 3 4 5 6 7; do
  START=$((i * CHUNK)); END=$((START + CHUNK - 1)); [ $END -ge $TOTAL ] && END=$((TOTAL - 1))
  curl -s --max-time 1800 -H "Range: bytes=${START}-${END}" -o "part-$i" "$LOC" &
done; wait
cat part-* > linux.zip && rm -f part-*
unzip -t linux.zip   # No errors detected 才算完整
unzip -o -q linux.zip -d hppet-linux-x64
```

Windows / Android / Linux 三个 artifact 解压后都按 artifact 名分目录（`hppet-windows-x64/`、`hppet-linux-x64/`、`hppet-android/`），进入第 3.1 步展平。

## 3. 下载并整理产物

（下载方式见 3.0；本节以 `releases/app-v0.1.0/` 已展平为前提）

### 3.1 展平产物

```bash
find releases/app-v0.1.0 -mindepth 2 -type f \
  -exec cp {} releases/app-v0.1.0/ \;
rm -rf releases/app-v0.1.0/hppet-windows-x64 \
       releases/app-v0.1.0/hppet-linux-x64 \
       releases/app-v0.1.0/hppet-android
```

按客户端约定的文件名重命名：

| 平台 | 目标文件名 |
|---|---|
| Windows | `hppet-windows-x64-setup.exe` + `hppet-windows-x64-setup.exe.sig` |
| Linux | `hppet-linux-x86_64.AppImage` + `.sig`（如有）；同时保留 `.deb` |
| Android | `hppet-android-arm64-release.apk`、`hppet-android-x86_64-release.apk` |

`.sig` 必须和对应安装包一起上传，不能修改内容或文件名后缀。

生成校验文件：

```bash
cd releases/app-v0.1.0
sha256sum hppet-* > SHA256SUMS.txt
```

### 3.2 验证 APK 签名（正式签名构建必须做）

```bash
export JAVA_HOME="/c/Program Files/Android/Android Studio/jbr"   # Git Bash
APKSIGNER="$HOME/AppData/Local/Android/Sdk/build-tools/36.1.0/apksigner.bat"
"$APKSIGNER" verify --print-certs hppet-android-arm64-release.apk
```

确认输出 `CN=hppet, OU=Release` 且 SHA-256 指纹与上一版一致（同一 keystore）。

### 3.3 校验 updater 签名文件

`.sig` 内容应为 Tauri 签名（base64，解码后含 `trusted comment: ... file:hppet...`），随安装包成对上传：

```bash
base64 -d hppet-windows-x64-setup.exe.sig | head -c 200
```

## 4. 发布前检查

- [ ] `signed=true` 构建成功，Windows / Linux 均有 `.sig`
- [ ] APK 使用正式 release keystore 签名，且与上一版相同
- [ ] 三个平台版本号一致
- [ ] Windows 安装包可以安装并启动
- [ ] Linux AppImage 和 `.deb` 至少各验证一台机器
- [ ] Android arm64 真机安装、启动、连接测试
- [ ] `THIRD_PARTY_NOTICES.md` 和 `EasyTier-LICENSE.txt` 仍在包内
- [ ] `updates/latest.json` 尚未提前指向未发布资产

## 5. 创建 GitHub Release

> 本节只能在维护者明确要求发布时执行。

先用 draft 创建 Release，确认资产无误后再发布：

```bash
gh release create app-v0.1.0 \
  --title "hppet v0.1.0" \
  --notes "hppet v0.1.0" \
  --draft \
  releases/app-v0.1.0/*
```

检查 Release 页面：

- tag 为 `app-v0.1.0`
- 资产文件名和客户端 updater 约定一致
- `.sig` 与安装包成对存在
- Android APK 未被 GitHub 自动压缩/改名

如果使用上面的 `releases/app-v0.1.0/*` glob，创建前确认目录里只剩文件而不是 artifact 子目录。确认后发布：

```bash
gh release edit app-v0.1.0 --draft=false
```

也可以在 GitHub Release 页面点击 **Publish release**。

> Android 客户端只读取最新的非 prerelease `app-v*` Release；draft 不会对客户端可见。

## 6. 更新桌面自动更新清单

桌面端 updater 读取仓库 main 分支的：

```text
updates/latest.json
```

Release 发布后，把平台 URL 和 `.sig` 内容写入清单。示例：

```json
{
  "version": "0.1.0",
  "notes": "hppet v0.1.0",
  "pub_date": "2026-12-09T00:00:00Z",
  "platforms": {
    "windows-x86_64": {
      "signature": "（hppet-windows-x64-setup.exe.sig 的完整内容）",
      "url": "https://github.com/xhaoh94/hppet/releases/download/app-v0.1.0/hppet-windows-x64-setup.exe"
    },
    "linux-x86_64": {
      "signature": "（AppImage .sig 的完整内容）",
      "url": "https://github.com/xhaoh94/hppet/releases/download/app-v0.1.0/hppet-linux-x86_64.AppImage"
    }
  }
}
```

然后提交并推送（推送带重试）：

```bash
git add updates/latest.json
git commit -m "chore: publish desktop updater manifest for v0.1.1"
for i in $(seq 1 8); do git push && break; sleep 10; done
```

推送后验证线上生效：

```bash
curl -sL https://raw.githubusercontent.com/xhaoh94/hppet/main/updates/latest.json | head -8
gh release list --limit 2   # 新版本应为 Latest
```

建议用脚本从 `.sig` 文件直接生成清单，避免手抄出错：

```bash
node -e '
const fs = require("fs");
const b64 = (p) => fs.readFileSync(p, "utf8").trim();
fs.writeFileSync("updates/latest.json", JSON.stringify({
  version: "0.1.1",
  notes: "hppet v0.1.1",
  pub_date: new Date().toISOString().replace(/\.\d{3}Z$/, "Z"),
  platforms: {
    "windows-x86_64": {
      signature: b64("releases/app-v0.1.1/hppet-windows-x64-setup.exe.sig"),
      url: "https://github.com/xhaoh94/hppet/releases/download/app-v0.1.1/hppet-windows-x64-setup.exe",
    },
    "linux-x86_64": {
      signature: b64("releases/app-v0.1.1/hppet-linux-x86_64.AppImage.sig"),
      url: "https://github.com/xhaoh94/hppet/releases/download/app-v0.1.1/hppet-linux-x86_64.AppImage",
    },
  },
}, null, 2) + "\n");
'
```

注意顺序：**先发布 Release，再更新 `updates/latest.json`**。如果清单先指向 draft/不存在资产，客户端会检查失败。

Linux 的 `.deb` 不参与 Tauri 桌面 updater；自动更新只使用 AppImage。Windows 只上传 NSIS 安装包即可。

## 7. Android 内核发布（独立流程）

Android JNI 内核不在 app 发布 workflow 中构建，统一使用独立仓库 [xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel)：

```text
hppet_kernel → Actions → Build EasyTier JNI → Run workflow
```

填写 EasyTier tag（例如 `v2.7.1`）后，workflow 会构建并创建 `kernel-v2.7.1` Release，包含：

- `libeasytier_android_jni-<abi>-<tag>.so`
- `manifest.json`
- `SHA256SUMS.txt`

app 的 Android 客户端从 `hppet_kernel` 的 `kernel-*` Release 下载对应内核；桌面端则直接下载 EasyTier 官方 Release 的内核，不需要在 app 发布时打包。

FFI 仍由 `hppet_kernel` 的 **Build EasyTier FFI** workflow 独立发布为 `ffi-<tag>`，与 app 发布流程无关。

## 8. 回滚与补发

- 不要删除已发布 Release 的 tag 后重建同名 tag，客户端可能缓存旧清单。
- 发布错误版本时，优先发布一个新的 patch 版本，而不是覆盖旧资产。
- 必须替换资产时使用：

  ```bash
  gh release upload app-v0.1.0 <file> --clobber
  ```

  替换后同步更新 `updates/latest.json` 的签名和校验值。
- 如果 Android APK 签名不一致，不能通过覆盖安装修复，只能换新版本号并让用户卸载旧包。

## 9. 已知限制

- `signed=false` 只用于测试：Windows/Linux 不生成 updater `.sig`，Android 使用临时 debug keystore，不能用于自动更新。
- Windows 安装包目前没有 Authenticode 代码签名，可能出现 SmartScreen 提示；正式分发可另配代码签名证书。
- GitHub Actions 只能验证编译和打包，不能替代 TUN、VPN、niri/Wayland、真机安装等运行时测试。
- Android 发布前必须确认 `versionCode` 递增，且 release keystore 与上一版一致。