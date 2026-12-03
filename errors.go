package bilibili

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
)

// HTTPError 表示响应状态不符合接口的成功规则。
// Endpoint 去掉查询参数、用户信息和片段；不保存请求头、Cookie 或传输错误。
// Body 保留响应体的前 httpBodyLimit 字节，供调用方区分同一状态码的不同含义
// （例如 B 站 412 既可能是 `-412 request was banned`，也可能是验证页 HTML）。
// Body 不参与 Error() 的文本，也不应直接写入日志。
type HTTPError struct {
	Method     string
	Endpoint   string
	StatusCode int
	Body       []byte
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("%s %s: HTTP status %d", e.Method, e.Endpoint, e.StatusCode)
}

// httpBodyLimit 是 HTTPError 保留的响应体上限。错误响应体通常只有几十字节的
// code/message 信封，验证页 HTML 也就几 KB；截断是为了不让一次错误长期持有
// 整份响应。
const httpBodyLimit = 1024

// truncateBody 复制并截断响应体。复制而非切片，调用方改动返回的切片不会影响
// Resty 的缓冲区。
func truncateBody(body []byte) []byte {
	if len(body) == 0 {
		return nil
	}
	if len(body) > httpBodyLimit {
		body = body[:httpBodyLimit]
	}
	return bytes.Clone(body)
}

func newHTTPError(method, endpoint string, statusCode int, body []byte) *HTTPError {
	return &HTTPError{Method: method, Endpoint: safeEndpoint(endpoint), StatusCode: statusCode, Body: truncateBody(body)}
}

// redactTransportError 把 *url.Error 的 URL 收窄到 scheme、主机与路径。
// Resty 的传输错误带着完整请求 URL，query 里有 csrf、access_key 与 WBI 签名，
// 而 sendRaw 还会把脱敏后的端点一起写进消息：不剥掉其中的 query，一次超时就能
// 把凭证带进日志。返回副本，不改动调用方持有的错误。
func redactTransportError(err error) error {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return err
	}
	clone := *urlErr
	clone.URL = safeEndpoint(clone.URL)
	return &clone
}

// ParamError identifies an invalid request parameter. GoField includes a slice
// index when conversion of an element fails. Empty fields indicate a root error.
// Error omits parameter values and the cause text; Err may contain sensitive data.
type ParamError struct {
	RootType  string
	GoField   string
	Parameter string
	Location  string
	Err       error
	reason    string
}

func (e *ParamError) Error() string {
	reason := e.reason
	if reason == "" {
		reason = "parameter encoding failed"
	}
	return fmt.Sprintf("encode %s (Go field %s, parameter %s, location %s): %s",
		e.RootType, e.GoField, e.Parameter, e.Location, reason)
}

func (e *ParamError) Unwrap() error { return e.Err }

// DecodeError describes a failed response decode without including response values.
// Offset is one-based in the response body; zero means unavailable.
// Exact is false when only a custom decoder boundary or the root can be located.
type DecodeError struct {
	Method   string
	Endpoint string
	RootType string
	GoField  string
	JSONPath string
	Expected string
	Actual   string
	Offset   int64
	Exact    bool
	Err      error
}

func (e *DecodeError) Error() string {
	return fmt.Sprintf("%s %s: decode %s at %s (Go field %s, expected %s, got %s, offset %d, exact %t)",
		e.Method, e.Endpoint, e.RootType, e.JSONPath, e.GoField, e.Expected, e.Actual, e.Offset, e.Exact)
}

func (e *DecodeError) Unwrap() error { return e.Err }

func safeEndpoint(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "<invalid URL>"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String()
}

type Error struct {
	Code    int
	Message string
}

func (e Error) Error() string {
	return fmt.Sprintf("错误码: %d, 错误信息: %s", e.Code, e.Message)
}
