package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestComposePublicURLKeepsBucketPathAndRejectsAMissingBase(t *testing.T) {
	got, err := ComposePublicURL("https://cdn.example/", "media", "assets/1/a.png")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://cdn.example/media/assets/1/a.png" {
		t.Fatalf("url = %s", got)
	}
	if _, err := ComposePublicURL("", "media", "a.png"); !errors.Is(err, errPublicUnreachable) {
		t.Fatalf("empty base err = %v", err)
	}
	if _, err := ComposePublicURL("cdn.example", "media", "a.png"); !errors.Is(err, errPublicUnreachable) {
		t.Fatalf("schemeless base err = %v", err)
	}
}

func TestProbePublicObjectFailsClosedAndWriteErrorsStayFreeOfSecrets(t *testing.T) {
	secret := "AKIASECRETVALUE"
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		t.Fatalf("unexpected method %s", r.Method)
	}))
	defer ok.Close()
	if err := ProbePublicObject(context.Background(), ok.URL+"/media/assets/a.png"); err != nil {
		t.Fatal(err)
	}

	headDenied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer headDenied.Close()
	if err := ProbePublicObject(context.Background(), headDenied.URL+"/media/assets/a.png"); err != nil {
		t.Fatal(err)
	}

	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, secret, http.StatusForbidden)
	}))
	defer denied.Close()
	err := ProbePublicObject(context.Background(), denied.URL+"/media/assets/a.png")
	if !errors.Is(err, errPublicUnreachable) {
		t.Fatalf("denied err = %v", err)
	}
	message := UploadFailureMessage(err)
	if message != "公网地址不可访问" || strings.Contains(message, secret) {
		t.Fatalf("public failure message = %s", message)
	}
	writeMessage := UploadFailureMessage(errors.New("signature does not match " + secret))
	if writeMessage != "存储写入失败" || strings.Contains(writeMessage, secret) {
		t.Fatalf("write failure message = %s", writeMessage)
	}
}

func TestProbeFallsBackToAShortReadWhenHeadIsUnsupported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Range") != "bytes=0-0" {
			t.Fatalf("range = %s", r.Header.Get("Range"))
		}
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("x"))
	}))
	defer server.Close()
	if err := ProbePublicObject(context.Background(), server.URL+"/media/a.png"); err != nil {
		t.Fatal(err)
	}
}
