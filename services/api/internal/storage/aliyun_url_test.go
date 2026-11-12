package storage

import "testing"

func TestAliyunPublicURLEncodesNonASCIIOnce(t *testing.T) {
	got, err := aliyunPublicObjectURL(
		"https://oss-cn-shenzhen.aliyuncs.com",
		"oss-cn-shenzhen.aliyuncs.com",
		"tshop-dev",
		"assets/1/ast_1/猫.jpg",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/assets/1/ast_1/%E7%8C%AB.jpg"
	if got != want {
		t.Fatalf("url = %s", got)
	}
	spaced, err := aliyunPublicObjectURL(
		"https://oss-cn-shenzhen.aliyuncs.com",
		"oss-cn-shenzhen.aliyuncs.com",
		"tshop-dev",
		"assets/1/ast_1/下载 (1).png",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if spaced != "https://tshop-dev.oss-cn-shenzhen.aliyuncs.com/assets/1/ast_1/%E4%B8%8B%E8%BD%BD%20%281%29.png" {
		t.Fatalf("spaced url = %s", spaced)
	}
}
