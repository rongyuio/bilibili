package bilibili

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

// B 站 412 的两种含义只差响应体：接口被限流是 JSON 信封，账号被点名是验证页。
// 库必须把体交出来，否则调用方只能按状态码猜，而猜错的代价是继续往枪口上撞。
func TestHTTPErrorBodyDistinguishes412(t *testing.T) {
	cases := map[string]string{
		"throttled": `{"code":-412,"message":"request was banned","ttl":1}`,
		"banned":    `<html><title>bilibili验证</title><body>captcha</body></html>`,
	}
	seen := make(map[string]string, len(cases))
	for name, body := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPreconditionFailed)
			_, _ = io.WriteString(w, body)
		}))
		_, err := execute[any](context.Background(), New(), http.MethodGet, server.URL, nil)
		server.Close()

		var httpErr *HTTPError
		if !errors.As(err, &httpErr) {
			t.Fatalf("%s: 期望 *HTTPError，得到 %v", name, err)
		}
		if httpErr.StatusCode != http.StatusPreconditionFailed {
			t.Errorf("%s: StatusCode = %d, want 412", name, httpErr.StatusCode)
		}
		if string(httpErr.Body) != body {
			t.Errorf("%s: Body = %q, want %q", name, httpErr.Body, body)
		}
		if strings.Contains(httpErr.Error(), "banned") || strings.Contains(httpErr.Error(), "captcha") {
			t.Errorf("%s: Error() 不应包含响应体: %q", name, httpErr.Error())
		}
		seen[name] = string(httpErr.Body)
	}
	if seen["throttled"] == seen["banned"] {
		t.Error("两种 412 的响应体应当不同")
	}
}

func TestHTTPErrorBodyTruncated(t *testing.T) {
	body := make([]byte, httpBodyLimit*2)
	for i := range body {
		body[i] = 'x'
	}
	e := newHTTPError(http.MethodGet, "https://api.bilibili.com/x", http.StatusInternalServerError, body)
	if len(e.Body) != httpBodyLimit {
		t.Fatalf("len(Body) = %d, want %d", len(e.Body), httpBodyLimit)
	}
	e.Body[0] = 'y'
	if body[0] != 'x' {
		t.Error("Body 应当是响应体的副本")
	}
	if got := newHTTPError(http.MethodGet, "https://api.bilibili.com/x", http.StatusInternalServerError, nil); got.Body != nil {
		t.Errorf("空响应体的 Body = %q, want nil", got.Body)
	}
}

// 传输错误的 URL 里有 csrf、access_key 与 WBI 签名，不能进错误文本与日志。
func TestRedactTransportError(t *testing.T) {
	inner := errors.New("boom")
	original := &url.Error{Op: "Get", URL: "https://api.bilibili.com/x?csrf=SECRET-JCT&room_id=1", Err: inner}
	redacted := redactTransportError(original)
	if strings.Contains(redacted.Error(), "SECRET-JCT") || strings.Contains(redacted.Error(), "room_id") {
		t.Fatalf("脱敏后仍带 query: %v", redacted)
	}
	if !errors.Is(redacted, inner) {
		t.Error("脱敏不应断开错误链")
	}
	if !strings.Contains(original.URL, "SECRET-JCT") {
		t.Error("不应改动调用方持有的错误")
	}
	if err := redactTransportError(inner); !errors.Is(err, inner) {
		t.Error("非传输错误应原样返回")
	}
}

// redactTestTransport 让请求在发出前失败，模拟断网与超时。
type redactTestTransport struct{}

func (redactTestTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial failed")
}

// 端到端：sendRaw 在包装传输错误之前脱敏，否则 csrf 会跟着 *url.Error 进日志。
func TestSendRawRedactsQuery(t *testing.T) {
	c := NewWithClient(resty.New().SetTransport(redactTestTransport{}))
	const endpoint = "https://api.bilibili.com/x/web-interface/nav?w_rid=SIGNED&csrf=SECRET-JCT"
	_, err := execute[any](context.Background(), c, http.MethodGet, endpoint, nil)
	if err == nil {
		t.Fatal("期望传输错误")
	}
	if strings.Contains(err.Error(), "SECRET-JCT") || strings.Contains(err.Error(), "w_rid") {
		t.Fatalf("错误文本带 query: %v", err)
	}
	if !strings.Contains(err.Error(), "api.bilibili.com/x/web-interface/nav") {
		t.Errorf("错误文本应保留端点: %v", err)
	}
}
