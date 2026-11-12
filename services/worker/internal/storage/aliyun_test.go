package storage

import "testing"

func TestWorkerAliyunPublicURLUsesVirtualHost(t *testing.T) {
	client, err := New("oss-cn-shenzhen.aliyuncs.com", "test-key", "test-secret", "tshop-dev", "https://oss-cn-shenzhen.aliyuncs.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if !client.aliyun || client.mc != nil {
		t.Fatal("aliyun endpoint still opened an S3 client")
	}
	got, err := aliyunPublicObjectURL(client.publicURL, client.endpoint, client.bucket, "works/a.mp4", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/works/a.mp4" {
		t.Fatalf("url = %s", got)
	}
	if client.ObjectKeyFromURL(got) != "works/a.mp4" {
		t.Fatalf("object key = %s", client.ObjectKeyFromURL(got))
	}
}
