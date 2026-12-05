# Codex Dynamic Fast

CLIProxyAPI（CPA）的独立本地插件：对当前已注册的 Codex 基础模型，在请求时识别速度后缀。不修改 CPA 本体，不生成或定时同步模型别名。

```text
gpt-6.1-terra-fast(xhigh)      → gpt-6.1-terra(xhigh) + service_tier: priority
gpt-6.1-terra-ultrafast(xhigh) → gpt-6.1-terra(xhigh) + service_tier: ultrafast
```

Ultrafast 支持 Responses、Chat Completions 及其流式请求、compact 和相应 WebSocket 路径。

模型前缀和 thinking 后缀会保留。普通模型请求不受影响；认证模型目录中已注册的完整 `-fast` 或 `-ultrafast` 名称优先。插件只使用宿主提供的 `host.auth.models` 查询，不读取凭据文件，也不记录或直接联网发送请求。作为宿主进程内插件，CPA 仍会将请求数据传入插件内存；它不是安全沙箱。

## 构建

需要 Go 1.26 或更新版本、支持 CGO 的 C 编译器，以及与运行 CPA 的机器兼容的系统库和架构。本版本在 Linux amd64、Go 1.27.3 和 CPA 8.0.76 上测试。

```sh
CGO_ENABLED=1 go test -race ./...
go vet ./...
CGO_ENABLED=1 go build -buildmode=c-shared -o codex-provider-fast-v0.2.5.so .
```

将编译产物放入 CPA 配置的插件目录对应系统和架构的子目录，在 `plugins.configs` 中启用 ID `codex-provider-fast`。CPA 的插件配置热加载不要求重启 CPA；启用后应通过 CPA 管理接口检查插件已注册且有效启用，并发送测试请求。修改既有配置前请先核实目录和其他插件，不要将带真实密钥的配置文件提交到 Git。

```yaml
plugins:
  enabled: true
  configs:
    codex-provider-fast:
      enabled: true
```

此片段仅供说明，不要用它覆盖整个现有配置文件。未来升级 CPA 后应重新测试插件 ABI、模型映射与实际出站的 `service_tier`，不保证任意版本的插件接口兼容。

## 最终档位兼容桥接

对经过 CPA 8.0.76 源格式转换后会丢失 Ultrafast 的 Codex 调用入口，0.2.5 提供默认关闭的最终档位桥接。必须成套安装下面的最终 payload 规则，验证后才将本插件配置 `ultrafast_finalizer_bridge` 设为 `true`；仅安装新版 `.so` 不会自动解除保护。

```yaml
requests:
  payload:
    override:
      - models:
          - name: "*-ultrafast"
            protocol: "codex"
            from-protocol: "claude"
            headers:
              X-CPA-Codex-Dynamic-Tier: "ultrafast-v1"
        params:
          service_tier: "ultrafast"
plugins:
  configs:
    codex-provider-fast:
      enabled: true
      ultrafast_finalizer_bridge: true
```

这是局部配置示意，不可覆盖整份配置或原有 override 列表。先检查后续 `override-raw`、`replace`、`filter` 是否有冲突，再追加此条；不要使用没有 marker 限定的裸通配规则。

`X-CPA-Codex-Dynamic-Tier` 是插件保留的非敏感 header。客户端同名输入会被清除；只有宿主 RequestID 对应的动态命中校验通过后，插件才生成标记供最终规则使用。它不用于身份认证，不包含凭据、账号或请求内容；不能保证所有传输路径都不转发该标记。显式完整名称和普通请求不生成标记。

桥接开关表示安装流程已确认配套规则，不是插件实时检测规则的能力。日后单独删除或覆盖规则仍可能丢失档位。回滚应先恢复旧插件或关闭桥接保护，再移除本次新增规则，不要先删规则而保持桥接开启。

## 管理面板

0.2.3 起，插件有效启用后在管理面板侧栏提供“Codex 动态加速”入口。刷新面板后点击即可查看构建版本、Fast / Ultrafast 用法和协议边界；“插件管理 → 已安装”中仍以 ID `codex-provider-fast` 标识。无需修改管理面板静态文件或重启 CPA。

页面由插件内嵌，通过原生资源路径 `GET /v0/resource/plugins/codex-provider-fast/ui` 提供，不依赖外部资源。该路径是未认证的静态说明页，不展示实时状态、凭据、账号或请求记录。宿主资源仅支持 GET，HEAD 返回 404，不能用 `curl -I` 判断页面是否可用。

升级既有安装时，保留旧版本文件并通过官方 `plugins.configs.codex-provider-fast.store.version` 选择新版。应先在隔离环境验证热切换与回滚，检查实际运行 metadata 版本、菜单和页面，而不仅检查磁盘文件名。热替换不承诺零请求损失。

## 行为和限制

- 只接管支持的文本请求接口，以及认证模型目录中存在的 Codex 基础模型；未知模型交回 CPA 的正常路由。目录接口不包含可靠的输出模态信息，也不一定包含其他插件的静态注册模型，因此不能保证识别所有自定义非文本模型或所有其他插件注册的显式 Fast 别名。内置排除 `gpt-image-*`。
- CPA 的其他模型路由插件若处理同名请求，可能与本插件产生竞争；安装其他路由或静态模型插件后需要重新验证原有路由和显式别名。
- 插件按后缀请求 `priority` 或 `ultrafast`，但 CPA 随后的 payload 配置或其他扩展可能覆盖该值；发送参数不代表上游一定授予某种计费或加速档位。响应中的 `default` 也不能单独作为请求参数失效的证据，两者应分别核实。插件热替换、宿主回调失败等特殊情况下，宿主的 fail-open 行为也不能提供严格的端到端档位保证。
- CPA 8.0.76 的 Fast WebSocket 原连接在带 `previous_response_id` 续接时可能返回 1012。隔离测试中，Codex CLI 0.166.0 能重新连接并重放用户和工具上下文完成一个工具调用回合；其他客户端需要支持自行重放，不能将其视为原连接透明续接。

## 安全与发布

这是本地实现，不是 CPA 官方插件。发布前请检查仓库内容，勿提交 `.env`、真实 CPA 配置、认证文件、令牌、运行日志或编译产物。
