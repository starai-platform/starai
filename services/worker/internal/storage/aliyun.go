package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func isAliyunOSSHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	if slash := strings.Index(host, "/"); slash >= 0 {
		host = host[:slash]
	}
	if port := strings.LastIndex(host, ":"); port >= 0 {
		host = host[:port]
	}
	return host == "aliyuncs.com" || strings.HasSuffix(host, ".aliyuncs.com")
}

func aliyunVirtualHost(host, bucket string) string {
	if strings.HasPrefix(strings.ToLower(host), strings.ToLower(bucket)+".") {
		return host
	}
	return bucket + "." + host
}

func escapeOSSKey(objectKey string) string {
	parts := strings.Split(objectKey, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func aliyunPublicObjectURL(publicURL, endpoint, bucket, objectName string, useSSL bool) (string, error) {
	objectName = strings.TrimLeft(objectName, "/")
	bucket = strings.Trim(bucket, "/")
	if objectName == "" || bucket == "" {
		return "", fmt.Errorf("aliyun oss public url is incomplete")
	}
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if base == "" {
		scheme := "http"
		if useSSL {
			scheme = "https"
		}
		endpoint = strings.TrimSpace(endpoint)
		if endpoint == "" {
			return "", fmt.Errorf("aliyun oss public url is incomplete")
		}
		base = scheme + "://" + endpoint
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("aliyun oss public url is invalid")
	}
	escaped := escapeOSSKey(objectName)
	if isAliyunOSSHost(parsed.Hostname()) {
		parsed.Host = aliyunVirtualHost(parsed.Host, bucket)
		parsed.Path = "/" + escaped
	} else {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + escaped
	}
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func ossStringToSign(method, contentType, date, objectACL, bucket, objectKey string) string {
	canonicalHeaders := ""
	if objectACL != "" {
		canonicalHeaders = "x-oss-object-acl:" + objectACL + "\n"
	}
	return method + "\n\n" + contentType + "\n" + date + "\n" + canonicalHeaders + "/" + bucket + "/" + strings.TrimLeft(objectKey, "/")
}

func (c *Client) ossRequestURL(objectKey string) string {
	scheme := "https"
	if !c.useSSL {
		scheme = "http"
	}
	escaped := escapeOSSKey(strings.TrimLeft(objectKey, "/"))
	host := c.endpoint
	if strings.Contains(host, ":") || net.ParseIP(host) != nil {
		return scheme + "://" + host + "/" + c.bucket + "/" + escaped
	}
	return scheme + "://" + aliyunVirtualHost(host, c.bucket) + "/" + escaped
}

func (c *Client) ossDo(ctx context.Context, method, objectKey, contentType, objectACL string, body []byte) error {
	objectKey = strings.TrimLeft(objectKey, "/")
	date := time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")
	stringToSign := ossStringToSign(method, contentType, date, objectACL, c.bucket, objectKey)
	mac := hmac.New(sha1.New, []byte(c.secretKey))
	_, _ = mac.Write([]byte(stringToSign))
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.ossRequestURL(objectKey), reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.ContentLength = int64(len(body))
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if objectACL != "" {
		req.Header.Set("x-oss-object-acl", objectACL)
	}
	req.Header.Set("Date", date)
	req.Header.Set("Authorization", "OSS "+c.accessKey+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("aliyun oss %s status %d", method, resp.StatusCode)
		return fmt.Errorf("aliyun oss %s status %d", method, resp.StatusCode)
	}
	return nil
}

func (c *Client) uploadAliyun(ctx context.Context, objectName, contentType string, r io.Reader, size int64) (string, error) {
	if size < 0 {
		return "", fmt.Errorf("aliyun oss upload size is invalid")
	}
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil || int64(len(data)) != size {
		return "", fmt.Errorf("aliyun oss upload size does not match")
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	if err = c.ossDo(ctx, http.MethodPut, objectName, contentType, "public-read", data); err != nil {
		return "", err
	}
	return aliyunPublicObjectURL(c.publicURL, c.endpoint, c.bucket, objectName, c.useSSL)
}

func (c *Client) readAliyun(ctx context.Context, objectName string, maxBytes int64) ([]byte, error) {
	objectName = strings.TrimLeft(objectName, "/")
	date := time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")
	stringToSign := ossStringToSign(http.MethodGet, "", date, "", c.bucket, objectName)
	mac := hmac.New(sha1.New, []byte(c.secretKey))
	_, _ = mac.Write([]byte(stringToSign))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ossRequestURL(objectName), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Date", date)
	req.Header.Set("Authorization", "OSS "+c.accessKey+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("aliyun oss GET status %d", resp.StatusCode)
		return nil, fmt.Errorf("aliyun oss GET status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("object exceeds size limit")
	}
	return data, nil
}

func (c *Client) aliyunObjectKey(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return ""
	}
	path := strings.TrimPrefix(parsed.Path, "/")
	endpointHost := c.endpoint
	if colon := strings.LastIndex(endpointHost, ":"); colon >= 0 && !strings.Contains(endpointHost, "]") {
		endpointHost = endpointHost[:colon]
	}
	if strings.EqualFold(parsed.Hostname(), aliyunVirtualHost(endpointHost, c.bucket)) {
		return path
	}
	if strings.EqualFold(parsed.Hostname(), endpointHost) {
		return strings.TrimPrefix(path, c.bucket+"/")
	}
	base, err := url.Parse(c.publicURL)
	if err != nil || base.Host == "" || !strings.EqualFold(parsed.Host, base.Host) {
		return ""
	}
	basePath := strings.Trim(base.Path, "/")
	if basePath != "" {
		path = strings.TrimPrefix(path, basePath+"/")
	}
	return strings.TrimPrefix(path, "/")
}
