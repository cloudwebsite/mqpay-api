package v1

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestReadEpayParamsBodyWinsOverEmptyQueryPID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	form := url.Values{}
	form.Set("pid", "mq_abc")
	form.Set("out_trade_no", "T1")
	form.Set("money", "1.00")
	req := httptest.NewRequest(http.MethodPost, "/submit.php?pid=", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	got := readEpayParams(c)
	if got["pid"] != "mq_abc" || got["out_trade_no"] != "T1" {
		t.Fatalf("got %#v", got)
	}
}

func TestReadEpayParamsPlainBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := httptest.NewRequest(http.MethodPost, "/submit.php", strings.NewReader("pid=mq_plain&money=2.00"))
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	got := readEpayParams(c)
	if got["pid"] != "mq_plain" || got["money"] != "2.00" {
		t.Fatalf("got %#v", got)
	}
}

func TestReadEpayParamsMultipart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("pid", "mq_multi")
	_ = w.WriteField("type", "alipay")
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/submit.php", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	got := readEpayParams(c)
	if got["pid"] != "mq_multi" || got["type"] != "alipay" {
		t.Fatalf("got %#v", got)
	}
}

func TestReadEpayParamsPIDAlias(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := httptest.NewRequest(http.MethodGet, "/submit.php?PID=mq_upper&money=1.00", nil)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	got := readEpayParams(c)
	if got["pid"] != "mq_upper" {
		t.Fatalf("pid=%q params=%#v", got["pid"], got)
	}
	if _, ok := got["PID"]; ok {
		t.Fatal("PID alias should be removed so it is not signed twice")
	}
}
