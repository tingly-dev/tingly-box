# macOS 签名与公证（Developer ID + Notarization）

macOS 的 CLI 二进制（`tingly-box-macos-{arm64,amd64}.zip`）和桌面端
`TinglyBox.app`（`tingly-box-gui-macos-arm64.zip`）在发版时可以用 Apple
Developer ID 签名并公证。**全部可选**：没配置 secrets 时自动回退为原来的
ad-hoc 签名，fork、PR 检查和没有开发者账号的机器照常构建。

实现只有一个脚本 `build/darwin/sign.sh`，CI（`release-cli.yml`、
`release-gui.yml`）和本地（`task darwin:package` / `darwin:sign` /
`darwin:sign:notarize`）共用。

## 1 三种模式

`build/darwin/sign.sh mode` 按环境变量决定：

| 模式 | 条件 | 结果 | 用户首次打开浏览器下载的包 |
|---|---|---|---|
| `adhoc` | 没有签名证书 | ad-hoc 签名（与以前相同） | 被拦，需「隐私与安全性 → 仍要打开」 |
| `sign` | 有证书，无公证凭据 | Developer ID + hardened runtime + 时间戳 | **仍被拦**（未公证），只作过渡 |
| `notarize` | 证书 + 公证凭据 | 上面再加公证；`.app` 装订（staple）票据 | 正常打开，只有一次「从互联网下载」确认 |

规则：

- **配置了就必须成功**。证书导入失败、密码错、证书类型不对、公证被拒，都让构建失败，
  不静默回退成未签名包（否则发出去的东西和预期不一致却没人发现）。只有「什么都没配」才回退。
- 两种模式都带 `sandbox/macvm/vz.entitlements`（`com.apple.security.virtualization`），
  macvm 沙箱要它（`sandbox-macvm.md` §6）。该 entitlement 不受限，Developer ID 和 ad-hoc 都能用，
  无需 provisioning profile。
- CLI 是裸 Mach-O，Apple 不支持把票据装订到裸二进制：公证后 Gatekeeper 在线查票据。
  `.app` 在打 zip 之前 staple，票据随 zip 发出，离线也能验证。
- 发布说明里「macOS 未签名，需 Open Anyway」那句，只在 GUI 处于 `notarize` 模式时换成
  「已签名并公证」（`release-gui.yml` 的 publish 读 `macos-signing-mode.txt`，它不是 release 资产）。

## 2 符合的 Apple 要求（2026 年核对）

依据 Apple「Notarizing macOS software before distribution」与「Customizing the notarization workflow」：

- 证书必须是 **Developer ID Application**（不能是 Apple Development、Mac App Distribution 或 ad-hoc）。
- 开启 **Hardened Runtime**（`codesign --options runtime`）。
- 带 **安全时间戳**（`codesign --timestamp`）。证书过期后，带时间戳的旧版本仍然有效。
- 不含 `com.apple.security.get-task-allow`；entitlements 是合法 XML plist。
- 链接 macOS 10.9+ SDK（我们是 12.0）。
- 用 **`xcrun notarytool`** 提交（`altool` 自 2023-11-01 起已不被接受），用 **`xcrun stapler`** 装订。
- 不用 `codesign --deep` 做 Developer ID 签名（Apple 不建议）；bundle 只有一个可执行文件，直接签 bundle。

## 3 需要配置的 GitHub Secrets

仓库 **Settings → Secrets and variables → Actions → New repository secret**。
`release.yml` 用 `secrets: inherit` 把它们传给 `release-cli.yml` / `release-gui.yml`。

| Secret | 必需 | 内容 |
|---|---|---|
| `APPLE_CERTIFICATE_P12_BASE64` | 签名必需 | Developer ID Application 证书**连同私钥**导出的 `.p12`，再 base64 |
| `APPLE_CERTIFICATE_PASSWORD` | 签名必需 | 导出 `.p12` 时设的密码 |
| `APPLE_TEAM_ID` | 建议 | 10 位 Team ID；用 Apple ID 方式公证时必需 |
| `APPLE_SIGNING_IDENTITY` | 可选 | 证书全名或 SHA-1；不填则自动取 `.p12` 里第一个 Developer ID Application |
| **公证方式 A（推荐）：App Store Connect API Key** | | |
| `APPLE_API_KEY` | 公证必需 | `.p8` 文件全文（`-----BEGIN PRIVATE KEY-----` 开头），或它的 base64 |
| `APPLE_API_KEY_ID` | 公证必需 | Key ID（10 位） |
| `APPLE_API_ISSUER_ID` | 公证必需 | Issuer ID（UUID） |
| **公证方式 B（备选）：Apple ID** | | |
| `APPLE_ID` | 公证必需 | 开发者账号的 Apple ID 邮箱 |
| `APPLE_APP_SPECIFIC_PASSWORD` | 公证必需 | App 专用密码（不是 Apple ID 登录密码） |

A、B 选一套即可；都配时 A 优先。推荐 A：不绑定个人 Apple ID，不受双重认证和改密影响，可随时吊销。

## 4 一步步获取

前提：已加入 Apple Developer Program（个人或组织，年费会员）。**Developer ID 证书只有账号的
Account Holder 能创建**；组织账号由 Account Holder 操作，或让其授予相应权限。以下在一台 Mac 上完成。

### 4.1 创建证书签名请求（CSR）

1. 打开「钥匙串访问」→ 菜单「钥匙串访问 → 证书助理 → 从证书颁发机构请求证书…」。
2. 填邮箱、常用名（如 `Tingly Developer ID`），CA 邮箱留空，选「**存储到磁盘**」，生成 `CertificateSigningRequest.certSigningRequest`。
   私钥同时生成在这台 Mac 的登录钥匙串里。

### 4.2 创建 Developer ID Application 证书

1. 打开 <https://developer.apple.com/account/resources/certificates/list>，点 **+**。
2. 选 **Developer ID Application**（不是 Developer ID Installer，那是签 `.pkg` 的）→ Continue。
3. Profile Type 选 **G2 Sub-CA**（Xcode 11.4.1 之后的默认）→ 上传上一步的 CSR → Continue → Download 得到 `developerID_application.cer`。
4. 双击 `.cer` 导入登录钥匙串。在终端确认：

   ```sh
   security find-identity -v -p codesigning
   # 1) ABCDEF... "Developer ID Application: Your Name (TEAMID1234)"
   ```

   括号里的 10 位就是 **Team ID**（也可在 <https://developer.apple.com/account> 的 Membership details 看到）→ 填 `APPLE_TEAM_ID`。
   引号里的全名（或前面的 SHA-1）可填 `APPLE_SIGNING_IDENTITY`（可选）。

### 4.3 导出 `.p12` 并转 base64

1. 「钥匙串访问」→ 登录 →「我的证书」，找到 `Developer ID Application: …`，**展开能看到私钥**才对
   （没有私钥说明 CSR 不是在这台 Mac 上生成的，需要回到 4.1 重做）。
2. 右键证书 →「导出…」→ 格式「个人信息交换 (.p12)」→ 设一个强密码 → 得到 `DeveloperID.p12`。
   这个密码填 `APPLE_CERTIFICATE_PASSWORD`。
3. 转 base64 并复制：

   ```sh
   base64 -i DeveloperID.p12 | pbcopy
   ```

   粘贴到 `APPLE_CERTIFICATE_P12_BASE64`。之后妥善保管或删除本地 `.p12`。

### 4.4 公证凭据 A：App Store Connect API Key（推荐）

1. 打开 <https://appstoreconnect.apple.com/access/integrations/api>（「用户和访问 → 集成 → App Store Connect API」），
   首次使用需 Account Holder 点「请求访问」。
2. 在「团队密钥」页点 **+**，名称如 `tingly-ci-notary`，访问权限选 **Developer**（公证够用，权限最小）→ 生成。
3. 页面顶部的 **Issuer ID** → `APPLE_API_ISSUER_ID`；该行的 **Key ID** → `APPLE_API_KEY_ID`。
4. 点「下载 API 密钥」得到 `AuthKey_<KeyID>.p8`。**只能下载一次**。把全文放进 `APPLE_API_KEY`：

   ```sh
   pbcopy < AuthKey_XXXXXXXXXX.p8
   ```

### 4.5 公证凭据 B：Apple ID + App 专用密码（备选）

1. 打开 <https://account.apple.com> →「登录与安全」→「App 专用密码」→ 生成，名称如 `tingly-notary`。
2. 填 `APPLE_ID`（Apple ID 邮箱）、`APPLE_APP_SPECIFIC_PASSWORD`（`xxxx-xxxx-xxxx-xxxx`）、`APPLE_TEAM_ID`。

### 4.6 写入 GitHub

网页逐个添加，或用 gh（在仓库目录下）：

```sh
base64 -i DeveloperID.p12 | gh secret set APPLE_CERTIFICATE_P12_BASE64
gh secret set APPLE_CERTIFICATE_PASSWORD        # 交互输入
gh secret set APPLE_TEAM_ID --body TEAMID1234
gh secret set APPLE_API_KEY < AuthKey_XXXXXXXXXX.p8
gh secret set APPLE_API_KEY_ID --body XXXXXXXXXX
gh secret set APPLE_API_ISSUER_ID --body 00000000-0000-0000-0000-000000000000
```

需要更严的控制时，可以把它们放进一个带审批的 Environment，再给 macOS 的构建 job 加 `environment:`；目前用仓库级 secrets。
fork 来的 PR 拿不到 secrets，PR 检查走 ad-hoc 回退，这是预期行为。

## 5 先在本地验证（建议）

在装好证书的 Mac 上，先确认整条链路，再等正式发版：

```sh
# 一次性：把公证凭据存进钥匙串
xcrun notarytool store-credentials tingly-notary \
  --key AuthKey_XXXXXXXXXX.p8 --key-id XXXXXXXXXX --issuer <Issuer ID>

export APPLE_SIGNING_IDENTITY="Developer ID Application: Your Name (TEAMID1234)"
export APPLE_NOTARY_PROFILE=tingly-notary
task darwin:sign:notarize          # 构建 → 签名 → 公证 → staple → 校验
spctl --assess --type execute -vv bin/TinglyBox.app   # 应显示 source=Notarized Developer ID
```

不设这些变量时 `task darwin:package` 与以前一样 ad-hoc 签名。

## 6 发版后核对

- Actions 中 `Release GUI` / `Release CLI` 的 Step Summary 会写出 `macOS signing …: notarize`。
- 下载 release 里的 zip 解压后：

  ```sh
  codesign -dvv TinglyBox.app 2>&1 | grep -E 'Authority=Developer ID|flags'
  xcrun stapler validate TinglyBox.app
  spctl --assess --type execute -vv TinglyBox.app
  spctl --assess --type execute -vv tingly-box      # CLI：在线查票据
  ```

- 公证失败时，日志里有 `notarytool log` 的 JSON，逐条列出被拒原因。

## 7 维护

- **证书有效期 5 年**。到期前在 4.2 重新签发，按 4.3 更新两个证书 secrets。已发布版本有时间戳，不受影响。
- 证书或私钥泄露：在开发者后台吊销证书，并联系 Apple 吊销对应公证票据。
- API Key 泄露或人员变动：在 App Store Connect 吊销该 Key，生成新 Key 更新三个 secrets。
- npm 路径（`npx tingly-box-gui`）：shim 只在 `codesign --verify` 失败时才 ad-hoc 重签（`build/npx/shared/gui.js`），
  正常解压的 Developer ID 签名不会被覆盖。
- 未做：DMG / pkg、Windows Authenticode 签名。release 资产名是 npm shim 的契约，仍为 zip。
