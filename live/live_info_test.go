package live

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/rongyuio/bilibili"
)

// liveInfoClientForTest 把 live_info.go 里的线上 URL 指向本地测试服务。
func liveInfoClientForTest(t *testing.T, endpoint string) *Client {
	t.Helper()
	target, err := url.Parse(endpoint)
	if err != nil {
		t.Fatalf("解析测试服务地址失败: %v", err)
	}
	root := bilibili.NewWithClient(resty.New().SetTransport(&liveAreaRoomRoundTripper{target: target}))
	return New(root)
}

// req_biz 是必填的固定值：留空上游会回 -400 请求错误，因此零值也必须发出去。
func TestGetRoomBaseInfoParamEncoding(t *testing.T) {
	var query url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"0","data":{"by_room_ids":{}}}`))
	}))
	defer server.Close()

	client := liveInfoClientForTest(t, server.URL)
	if _, err := client.GetRoomBaseInfo(context.Background(), GetRoomBaseInfoParam{RoomIDs: []int64{1, 2}}); err != nil {
		t.Fatalf("GetRoomBaseInfo 返回错误: %v", err)
	}
	if got := query.Get("req_biz"); got != "web_room_componet" {
		t.Errorf("req_biz = %q, want web_room_componet", got)
	}
	if got := query["room_ids"]; len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Errorf("room_ids = %v, want [1 2]（重复参数形态）", got)
	}
}

func TestGetRoomPlayInfoParamEncoding(t *testing.T) {
	var query url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"0","data":{}}`))
	}))
	defer server.Close()

	client := liveInfoClientForTest(t, server.URL)
	param := GetRoomPlayInfoParam{
		RoomID:        1,
		Protocol:      "0,1",
		Format:        "0,1,2",
		Codec:         "0,1,2",
		Eotf:          "0,1,2",
		SupportedDRMs: "0,1,2,3",
		WebLocation:   "444.8",
	}
	if _, err := client.GetRoomPlayInfo(context.Background(), param); err != nil {
		t.Fatalf("GetRoomPlayInfo 返回错误: %v", err)
	}
	want := map[string]string{
		"room_id":        "1",
		"protocol":       "0,1",
		"format":         "0,1,2",
		"codec":          "0,1,2",
		"eotf":           "0,1,2",
		"supported_drms": "0,1,2,3",
		"web_location":   "444.8",
	}
	for key, value := range want {
		if got := query.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}
