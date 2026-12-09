package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	errStorageWrite      = errors.New("存储写入失败")
	errPublicUnreachable = errors.New("公网地址不可访问")
)

// UploadFailureMessage is the reason shown for one failed file. It never includes credentials.
func UploadFailureMessage(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errPublicUnreachable) {
		return errPublicUnreachable.Error()
	}
	return errStorageWrite.Error()
}

// ComposePublicURL keeps the existing {public_url}/{bucket}/{object} path.
func ComposePublicURL(publicURL, bucket, objectName string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	bucket = strings.Trim(bucket, "/")
	objectName = strings.TrimLeft(objectName, "/")
	if base == "" || bucket == "" || objectName == "" {
		return "", errPublicUnreachable
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errPublicUnreachable
	}
	return base + "/" + bucket + "/" + objectName, nil
}

// ProbePublicObject confirms the stored object can be read without credentials.
func ProbePublicObject(ctx context.Context, rawURL string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	status, err := probeStatus(ctx, http.MethodHead, rawURL)
	if err == nil && status >= 200 && status < 300 {
		return nil
	}
	status, err = probeStatus(ctx, http.MethodGet, rawURL)
	if err != nil || status < 200 || status >= 300 {
		return errPublicUnreachable
	}
	return nil
}

func probeStatus(ctx context.Context, method, rawURL string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, err
	}
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-0")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64))
	return resp.StatusCode, nil
}
