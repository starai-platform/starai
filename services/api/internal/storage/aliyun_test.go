package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAliyunPublicURLUsesVirtualHost(t *testing.T) {
	got, err := aliyunPublicObjectURL("https://oss-cn-shenzhen.aliyuncs.com", "oss-cn-shenzhen.aliyuncs.com", "tshop-dev", "assets/a.png", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/assets/a.png" {
		t.Fatalf("url = %s", got)
	}
	again, err := aliyunPublicObjectURL("https://tshop-dev.oss-cn-shenzhen.aliyuncs.com", "oss-cn-shenzhen.aliyuncs.com", "tshop-dev", "assets/a.png", true)
	if err != nil {
		t.Fatal(err)
	}
	if again != got {
		t.Fatalf("doubled host url = %s", again)
	}
}

func TestOSSStringToSignMatchesAliyunV1(t *testing.T) {
	got := ossStringToSign("PUT", "image/png", "Thu, 12 Nov 2026 07:48:00 GMT", "public-read", "tshop-dev", "assets/a.png")
	want := "PUT\n\nimage/png\nThu, 12 Nov 2026 07:48:00 GMT\nx-oss-object-acl:public-read\n/tshop-dev/assets/a.png"
	if got != want {
		t.Fatalf("string to sign = %q", got)
	}
}

func TestNewAliyunStoreSkipsS3BucketCheck(t *testing.T) {
	client, err := New("oss-cn-shenzhen.aliyuncs.com", "test-key", "test-secret", "tshop-dev", "https://oss-cn-shenzhen.aliyuncs.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if !client.aliyun || client.mc != nil {
		t.Fatal("aliyun endpoint still opened an S3 client")
	}
	if client.PublicURL("assets/a.png") != "https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/assets/a.png" {
		t.Fatalf("public url = %s", client.PublicURL("assets/a.png"))
	}
	if client.ObjectKeyFromURL("https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/assets/a.png") != "assets/a.png" {
		t.Fatalf("object key = %s", client.ObjectKeyFromURL("https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/assets/a.png"))
	}
}

func TestAliyunUploadSignsLikeOSSAndReturnsReadableURL(t *testing.T) {
	var method, acl, auth, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			method = r.Method
			acl = r.Header.Get("x-oss-object-acl")
			auth = r.Header.Get("Authorization")
			path = r.URL.Path
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{
		aliyun:    true,
		endpoint:  parsed.Host,
		accessKey: "test-key",
		secretKey: "test-secret",
		bucket:    "tshop-dev",
		publicURL: server.URL,
		useSSL:    false,
	}
	got, err := client.Upload(context.Background(), "assets/a.png", "image/png", strings.NewReader("png"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPut || acl != "public-read" || !strings.HasPrefix(auth, "OSS test-key:") {
		t.Fatalf("method=%s acl=%s auth=%s", method, acl, auth)
	}
	if path != "/tshop-dev/assets/a.png" {
		t.Fatalf("path = %s", path)
	}
	if got != server.URL+"/assets/a.png" {
		t.Fatalf("url = %s", got)
	}
}
