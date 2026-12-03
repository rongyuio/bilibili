# 请求与错误处理

[返回 README](../README.md)

本文代码片段中的 `ctx`、`client` 及业务参数由调用方提供；客户端导入路径为 `github.com/rongyuio/bilibili`。

## 术语

- `Client.Do` —— 调用方访问尚未封装接口的入口。
- `Execute` / `ExecuteRaw` —— 子包内部使用的两条请求入口，由 `export.go` 导出。`Execute` 处理标准 `code/message/data` 信封，`ExecuteRaw` 返回原始响应体。普通调用方不需要直接使用。
- 「逃生通道」—— 指 `Client.Do` 与 `Resty()`。前者复用完整请求链路；后者绕过签名、Cookie 存储与统一错误处理。

## 调用尚未封装的接口

使用 `Client.Do` 复用客户端的 Cookie、网络配置、签名和解码流程。以下函数只演示调用方式，需由调用方提供 context 和客户端：

```go
func loadAccount(ctx context.Context, client *bilibili.Client, mid string) error {
    var result struct {
        Mid  int64  `json:"mid"`
        Name string `json:"name"`
    }
    err := client.Do(ctx, bilibili.Request{
        Method: http.MethodGet,
        URL:    "https://api.bilibili.com/x/space/wbi/acc/info",
        Query:  url.Values{"mid": {mid}},
        WBI:    true,
    }, &result)
    if err != nil {
        return err
    }
    fmt.Println(result.Name)
    return nil
}
```

示例所需导入为 `github.com/rongyuio/bilibili`、`context`、`fmt`、`net/http`、`net/url`。

- `out` 接收响应的 `data`，不要再次包裹 `code/message/data`。传 `nil` 只检查 HTTP 状态及业务错误；传 `*json.RawMessage` 保留原始 `data`。
- `Query` 可与 `Form` 或 `JSON` 并用，但 `Form` 与 `JSON` 互斥。`JSON` 按标准库规则编码，包括字符串值；`Headers` 使用 `http.Header`。
- URL 自带查询参数会参与请求，同名键以 `Request.Query` 为准。WBI 只签查询参数，不签表单；签名请求的每个查询键必须只有一个值。CSRF 由调用方按接口要求放在查询或表单中。
- context 会传到 HTTP 请求和 WBI 密钥刷新；所有内置网络 API 同样以 context 为首参。通过 Resty 自行配置的重试策略仍然有效。

### `Client.Do` 契约

| 项目 | 行为 |
| --- | --- |
| URL | 必须是绝对 `http` / `https` URL，不能包含用户信息；库不限制域名 |
| Method | 必填，库不做方法推断 |
| Headers | 整体替换默认请求头；需要 User-Agent、Referer 时由调用方自行补齐 |
| Query | URL 自带查询参数与 `Request.Query` 合并，同名键以 `Request.Query` 为准 |
| Form / JSON | 互斥；同时设置返回错误 |
| WBI | 只对 query 签名，每个键只能有一个值；启用时清空 `Referer` |
| CSRF | 没有专用字段，按接口要求写入 `Query` 或 `Form` |
| `out == nil` | 只检查 HTTP 状态与业务码，不解码 `data` |
| 响应 Cookie | 成功、HTTP 错误与业务错误都会合并回客户端 |
| 容错解码 | 与内置接口一致，丢弃字段经 `SetDroppedFieldHandler` 上报 |
| 非标准信封 | `Do` 只处理标准信封；protobuf、XML、SVG、JS 等需要自行使用 `Resty()` 或子包内部的 `ExecuteRaw` |

`Do` 复用请求链路，但不复用内置接口的参数校验与业务语义。接口是否需要登录、CSRF、WBI 或特定请求头，仍由调用方按服务端要求提供。

## 内置接口的参数标签

内置接口先完成参数编码，再向请求应用 query、请求体和头部；编码失败不写入部分参数，也不会继续签名或发送请求。以下标签规则用于内置接口的参数结构体，不用于 `Client.Do` 的 JSON 对象。

| 规则 | 行为 |
| --- | --- |
| 未指定位置／`request:"query"` | 放入 URL 查询参数，POST 方法也不自动改为表单 |
| `request:"json"` | 作为 JSON 请求体字段，保留标准库编码语义 |
| `request:"form-data"` | 转换为 multipart 文本字段，由 Resty 构造请求体和 boundary |
| `request:"-"` | 跳过字段；未导出字段同样跳过 |
| `request:"field=name"` | 优先使用该名称，其次取 JSON 标签名，最后使用原有 snake_case 规则 |
| `request:"omitempty,default=1"` | 零值优先省略；未指定省略时才使用字符串默认值 |

保留历史零值语义：非 nil 指针即使指向零值也不算零值；空但非 nil 的切片不算零值。query 切片仍按元素转换后用逗号拼接，nil 切片为 `""`，其默认值继续不参与拼接；multipart 文本切片使用相同规则。JSON 中的 `default=1` 仍是字符串 `"1"`，不会按 Go 字段类型转换成数字。

只有 `request` 标签控制请求省略；`json:"-"` 不等于 `request:"-"`，`json:",omitempty"` 也不新增请求省略行为。nil 参数或 nil 指针继续视为未传参；非 nil 参数仅接受结构体或一层结构体指针。没有实际参与编码的字段时，请求保持原状。

query 可以与一种请求体并存。有实际参与编码的字段时，含 JSON 字段的请求设置 `application/json`；含 multipart 字段的请求由 Resty 构造请求体和 boundary；其余情况（包括只有 query 参数）设置 `application/x-www-form-urlencoded`。实际参与编码的字段若同时声明多个位置，或混用 JSON 与 multipart，返回错误；已被省略的字段不参与冲突判断。业务参数中已有实际用例：`dynamic.LikeDynamicParam`（`dynamic/dynamic_action.go`）、`wallet.GetUserWalletParam`（`wallet/wallet.go`）与 `creativecenter.RemoveDynamicOpusParam`（`creativecenter/opus.go`）使用 `request:"json"`，`video.CreateVideoSeriesParam`（`video/series.go`）使用 `request:"form-data"`。需要文件字段的接口（如 `dynamic.UploadDynamicBfs`）不把文件放进参数结构体，仍由专用实现通过 Resty 的文件字段构造 multipart 请求。


## 分类与判断

标准业务响应先判断 `code`，非零时返回业务错误；成功后再解码 `data`，解码失败时不写入部分结果。单个字段的 JSON 类型与模型不符属于例外：该字段被丢弃并上报，其余字段照常写入，见[单个字段类型不符时的容错](#单个字段类型不符时的容错)。

HTTP 状态不符合接口要求时，库返回可通过 `errors.As` 提取的 `*HTTPError`，包含 `Method`、`Endpoint`、`StatusCode` 和 `Body`。库生成的 Endpoint 去掉查询参数、用户信息和片段；不保存请求头与 Cookie。`Body` 保留响应体的前 1 KiB，用来区分同一状态码的不同含义——B 站 412 既可能是 `{"code":-412,"message":"request was banned"}`（接口限流），也可能是验证页 HTML（账号被点名），只看状态码分不开这两种。`Body` 不进入 `Error()` 的文本。

```go
if err != nil {
    var he *bilibili.HTTPError
    var be bilibili.Error
    switch {
    case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
        return
    case errors.As(err, &he):
        log.Printf("接口=%s %s HTTP状态=%d", he.Method, he.Endpoint, he.StatusCode)
    case errors.As(err, &be):
        log.Printf("业务错误码=%d", be.Code)
    default:
        // 参数与解码失败仍可继续用 errors.As 提取 ParamError、DecodeError。
        log.Print("请求失败")
    }
}
```

示例需要导入 `github.com/rongyuio/bilibili`、`context`、`errors`、`log`。HTTP 错误按各接口原有规则判定：普通请求、游客初始化和 WBI 要求 200；短链接要求 302；Cookie 刷新页面接受 2xx。HTTP 状态错误不自动触发重试。网络故障、取消和超时保留原始错误链，不转换成 HTTPError；其中的 `*url.Error` 会把 URL 收窄到 scheme、主机与路径，因此 query 里的 `csrf`、`access_key` 与 WBI 签名不会出现在错误文本里。绕过 `Execute` 自行发请求的子包用 `bilibili.RedactTransportError(err)` 取得同样效果。HTML 解析失败、缺少有效 Cookie、无效密钥等保持独立错误。

`Message` 仍保留服务端消息，`Body` 也原样保留上游内容，接口地址的清理不代表任意底层错误、服务端消息或响应体都经过脱敏。结构化记录优先选择接口、状态码和业务码；不要额外输出 `Body`、凭证、请求头或完整响应。

## 定位参数错误

```go
var pe *bilibili.ParamError
if errors.As(err, &pe) {
    log.Printf("参数类型=%s Go字段=%s 参数名=%s 位置=%s",
        pe.RootType, pe.GoField, pe.Parameter, pe.Location)
}
```

`GoField` 可为 `IDs[2]`；整体参数类型错误的字段、参数名和位置为空。JSON 编码错误定位到顶层参数字段，底层 `*json.MarshalerError` 等错误可继续解包；不会重复执行自定义编码器来探测内部路径。内置请求的错误外层还包含 HTTP 方法及去除查询参数的接口地址。

参数转换失败现在明确返回错误，不再静默变为空字符串。正常错误文本不包含参数值或原始错误文本；`ParamError.Err` 保留底层错误，可能含有原始值，不要直接写入日志。`Client.Do` 的手工 JSON 编码错误不转换为 `ParamError`。

## 定位反序列化失败

```go
var de *bilibili.DecodeError
if errors.As(err, &de) {
    log.Printf("接口=%s 类型=%s Go字段=%s JSON路径=%s 预期=%s 实际=%s 偏移=%d 精确=%t",
        de.Endpoint, de.RootType, de.GoField, de.JSONPath,
        de.Expected, de.Actual, de.Offset, de.Exact)
}
```

`JSONPath` 包含数组下标，例如 `$.data.items[3].modules.module_author.mid`；匿名结构通过根类型与 Go 字段链定位。`Offset` 从响应体第一个字节起按 1 计数，零表示不可用。原始错误保留在错误链中，包括可通过 `errors.As` 提取的 `*json.UnmarshalTypeError`。

正常响应只使用标准库解码，不额外遍历 JSON；解码失败后才会扫描：先尝试剪掉类型不兼容的字段重试，重试仍失败才生成诊断。诊断基于**未剪枝的原始响应体**，路径与偏移因此始终对应原始字节。自定义解码器不重复执行，最多定位到其字段边界，多个不确定边界退回共同父级并标记 `Exact=false`；语法错误只报告可用偏移量。诊断记录首个能确认的不匹配，不保证枚举所有问题。错误文本不包含字段值、完整响应或查询参数；JSON 路径中的 map 键仍来自响应，分享日志前请注意这一点。

先判断业务 `code`，再解码 `data`，避免业务错误被结果类型不匹配掩盖。`out=nil` 时不会检查 `data` 的字段类型。

## 单个字段类型不符时的容错

容错是全部内置接口的默认行为，定位是「兼容服务端局部字段漂移的降级解码」，不是无损解码。被丢弃的字段保持零值，零值可能与服务端明确返回的零值相同，不能据此判断「服务端没有提供该字段」。生产环境建议注册回调记录丢弃事件；测试环境可以把丢弃视为失败。

服务端偶尔会改变某个字段的 JSON 类型（例如动态的 `following` 在未登录时返回 `null`、登录态返回布尔、更早的样本返回数字）。这类漂移只会丢弃该字段，不会作废整条响应：

- 严格解码失败后，库把 JSON 类型与 Go 类型不兼容的叶子替换为 `null` 再解码一次。
- 根节点（`data` 本身）不参与容错，接口整体形态变化仍然返回 `DecodeError`。
- 实现了自定义 `UnmarshalJSON` / `UnmarshalText` 的类型是不透明边界，其内部失败不被容错。
- map 键无法转换、JSON 语法错误等无法靠丢弃字段修复的情况仍然报错。
- 容错成功时调用返回 `nil`，被丢弃的字段保持零值。

需要感知漂移时注册回调：

```go
client.SetDroppedFieldHandler(func(field bilibili.DroppedField) {
    log.Printf("接口=%s 类型=%s JSON路径=%s 预期=%s 实际=%s 偏移=%d",
        field.Endpoint, field.RootType, field.JSONPath,
        field.Expected, field.Actual, field.Offset)
})
```

`DroppedField` 包含 `Method`、`Endpoint`、`RootType`、`GoField`、`JSONPath`、`Expected`、`Actual`、`Offset`，不含字段值；与 `DecodeError` 不同，它没有 `Exact` 与 `Err` 字段。同一条响应可能触发多次调用，回调在请求的 goroutine 中执行，必须并发安全；不同请求之间也可能并发。传入 `nil` 只关闭上报，容错仍然开启。该设置与 Cookie、会话切换一样，必须在请求之外调用。

此前依赖「漂移字段会返回 `DecodeError`」做告警的代码，请改为在回调中记录。
