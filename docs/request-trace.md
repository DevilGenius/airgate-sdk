# 请求 Trace 的采集与内部传输

SDK 的 `sdkgo/requesttrace` 只采集有界原始诊断，不负责脱敏、持久化、保留期、计费或重试。Core 是落库前脱敏的唯一边界；策略与生命周期见 [Core 请求 Trace 文档](../../airgate-core/docs/request-trace.md)。

## 接入

`requesttrace.Start` 与 `capture.Finish` 用于插件内部的 HTTP 诊断采集。生成执行契约的 JSON 不包含原始诊断，插件不得把请求正文或凭证写进 `Failure.Message`。

普通生成和账号检测复用同一次 `Execute` 的失败结果。插件使用 `execution.ReadHTTPFailure` 读取 HTTP 错误，或使用 `result.WithUpstreamError` 附加终止错误事件。内部 gRPC 只在失败终帧的 `upstream_error_body` 中传递原文（最多 64 KiB，超限省略），不进入输出流、执行日志或计费证据。Core 通过 `result.UpstreamErrorBody()` 读取；管理员检测展示上游诊断，客户端响应另经 Core 策略处理。重试和调度只依赖结构化失败事实，不从错误原文推断可重试性。

主模型 HTTP 转发包装 `requesttrace.Transport`；WebSocket 使用 `requesttrace.WrapWebSocket`。复制实际发送的 URL、请求头、正文和读取到的响应/最近 SSE 或 WebSocket 数据事件，不改变网络载荷，不预读响应，不创建读协程。具有 GetBody 的请求读取独立 reader；其他请求随读取采集。

图片上传下载、BAS 附件上传、认证请求和辅助轮询不进入 trace。OpenAI 主请求使用 `buildForwardHTTPClient`；普通 `buildHTTPClient`、`imageDownloadHTTPClient` 和 imgen 下载客户端不安装 trace。新增模式复用主请求入口与 context 即可。

HTTP SSE 适配器识别 LF、CRLF、裸 CR 行分隔，包括跨读取边界的 CRLF；只在此适配器忽略流式 API 的 `[DONE]` 结束标记，避免覆盖最近载荷。通用 `ObserveEvent` 与 WebSocket 不解释这个标记，按原始载荷采集。采集与过滤都不会改写转发字节。

## 单次执行与健康反馈

插件将服务商错误归一为 `Failure.Class` 和 `Scope`，Core 不匹配提供商文案。`HTTPStatus` 只表示实际 HTTP 响应；错误事件内的状态码和 OAuth 刷新端点状态只用于诊断。`AccountDisabled` 需要明确账号失效的依据，普通 403 或临时刷新失败不能替代该信号。

固定等待时间用 `RetryAfter`。需要递增家族冷却时，由插件在 `ModelAccessDenied` 或 `RateLimited` 上设置 `ScopeModelFamily` 和 `Backoff.StepsMS`，不同时设置 `RetryAfter`。阶梯最多 16 档，严格递增，每档不超过 7 天。Core 按账号与执行模型家族维护计数，到末档后保持末档；同一账号及家族成功时重置计数，不提前解除仍生效的冷却。

`RefreshRequired` 仅表示 OAuth bearer 被 HTTP 401/403 明确拒绝。普通请求由 Core 在预算、执行证据、输出提交和重新准入允许时，签发带 `RefreshCredentials` 的新尝试；插件不能在同一次 `Execute` 内重发生成请求。账号检测只执行一次。流式中断即使保留健康分类，也不能将不确定执行改成拒绝或丢弃已有计量。

## 协议

`OutboundRequestDiagnostic` 只包含七个字段：transport=1、method=2、url=3、headers=4、body=5、status_code=6、body_original_size=7。该协议尚未发布，因此不保留已移除脱敏字段的编号或名称，也不提供兼容字段。

`body_original_size` 是采集元数据：用于区分完整正文与预算不足或读取不完整的正文，不是脱敏标记。SDK 不提供 BodyRedacted、BodyRedactionReason 或可信脱敏绕过。

原始诊断在内存和内部 gRPC 中可能包含凭证、会话标识和图片字节，不能直接记录到日志或数据库。Core 接收后统一清理 Header、URL、正文、错误摘要及事件明细，并在存储前生成 xxh3-128 会话指纹；插件不生成指纹。

## 限额与生命周期

每次插件 attempt 最多保留 8 个出站请求（最早一个及最近七个），诊断正文总预算 48 MiB，单个 SSE 数据事件最多 16 MiB。超过预算或已知采集不完整时省略请求正文并保留原长度；SDK gRPC 消息上限仍然适用。

Finish 无论成功失败都解除采集器对正文和工作缓冲区的引用，并拒绝迟到数据。失败快照的所有权转交 Core 异步队列，直到编码落库或丢弃；释放引用后由 Go GC 回收，不保证操作系统工作集立即下降。

正文/请求头复制在 Capture 锁外进行，发布时再次检查是否已完成；淘汰记录先从 Capture 中移除，再在锁外释放其缓冲区，避免 observer 锁阻塞整个采集器。

采集器原有性能数据见 [历史性能报告](../../airgate-core/docs/request-trace-performance.md)，迁移前的脱敏耗时不代表当前 SDK 热路径。
