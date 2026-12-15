# 生成 Trace 与会话诊断

## 生成请求：`execution.Executor.Execute`

Core Trace v3 由 Core 在入口采集。`request_trace_enabled` 默认关闭；开启后只为最终未成功的请求保存经过脱敏的入口信息、尝试引用和终态。它不采集插件的出站 URL、请求头、正文、SSE/WebSocket 帧或 continuation。详见 [Core 请求 Trace 文档](../../airgate-core/docs/request-trace.md)。

`Execute` 不需要启动 `sdkgo/requesttrace`。即使上游使用 WebSocket，也不改变生成契约。`execution.Result`、用量检查点和输出流都不是发送出站 Trace 的通道。不要将请求正文、凭证或错误原文写进 `Failure.Message`。

普通生成和账号检测共用一次 `Execute` 的失败结果。插件可使用 `execution.ReadHTTPFailure` 读取 HTTP 错误，或用 `result.WithUpstreamError` 附加终止错误事件。只有失败终帧的 `upstream_error_body` 传递这份原文（最多 64 KiB，超限省略），不进入结果 JSON、执行日志或计费证据。Core 通过 `result.UpstreamErrorBody()` 读取，管理员检测展示及客户端响应由 Core 分别处理。该字段不承载出站请求。

## 独立会话：`sdk.ForwardOutcome`

`requesttrace.Start`、`requesttrace.Transport` 和 `requesttrace.WrapWebSocket` 是可选的插件侧原始诊断工具。`capture.Finish(&outcome, err)` 只向失败的 `sdk.ForwardOutcome.FinalErrorDiagnostic` 转移快照。SDK 的独立入站 `HandleWebSocket` 会话可以返回此类型；插件内部沿用 `ForwardOutcome` 的 HTTP 代码不会因此自动上报给 Core。会话诊断不进入生成 Trace v3。

每次 `Start` 都应配对调用 `Finish`，包括成功、失败和提前退出。没有接收方时调用 `capture.Finish(nil, nil)` 释放引用，或直接禁用采集。结束后采集器拒绝迟到数据；已转移的快照由接收方持有。原始诊断可能含凭证和业务内容，不得直接记录或持久化。

- 每次采集最多保留 8 个出站请求（最早一个及最近七个），快照正文合计最多 48 MiB，单个诊断事件最多 16 MiB。这些限制只影响诊断，不改变业务载荷或转发字节。
- HTTP 包装器记录实际发送的 URL、请求头、正文及读到的响应。具有 `GetBody` 的请求读取独立 reader，否则随读取采集。`body_original_size` 大于正文长度表示省略或采集不完整，不代表已脱敏。
- HTTP SSE 支持 LF、CRLF 和裸 CR，仅在该适配器内忽略 `[DONE]`，以保留最近的数据事件。WebSocket 和 `ObserveEvent` 按原始载荷采集。会话完整消息超限时优先舍弃可选诊断。

## 执行失败与健康反馈

插件将服务商错误归一为 `Failure.Class` 和 `Scope`，Core 不匹配提供商文案。`HTTPStatus` 只表示实际 HTTP 响应；错误事件内的状态码和 OAuth 刷新端点状态只用于诊断。`AccountDisabled` 需要明确账号失效的依据，普通 403 或临时刷新失败不能替代该信号。

固定等待时间用 `RetryAfter`。需要递增家族冷却时，由插件在 `ModelAccessDenied` 或 `RateLimited` 上设置 `ScopeModelFamily` 和 `Backoff.StepsMS`，不同时设置 `RetryAfter`。阶梯最多 16 档，严格递增，每档不超过 7 天。Core 按账号与执行模型家族维护计数，到末档后保持末档；同一账号及家族成功时重置计数，不提前解除仍生效的冷却。

`RefreshRequired` 仅表示 OAuth bearer 被 HTTP 401/403 明确拒绝。普通请求由 Core 在预算、执行证据、输出提交和重新准入允许时，签发带 `RefreshCredentials` 的新尝试；插件不能在同一次 `Execute` 内重发生成请求。账号检测只执行一次。流式中断即使保留健康分类，也不能将不确定执行改成拒绝或丢弃已有计量。
