package handler

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/storage"
)

func TestConcurrentCarouselUploads(t *testing.T) {
	root := t.TempDir()
	local, err := storage.NewLocal(root, "https://images.example.org")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{storage: local}
	r := gin.New()
	r.POST("/admin/api/upload", h.AdminUpload)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="cover.png"`},
		"Content-Type":        {"image/png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte("\x89PNG\r\n\x1a\n")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	const total = 6
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, total)
	for range total {
		go func() {
			req := httptest.NewRequest("POST", "/admin/api/upload", bytes.NewReader(body.Bytes()))
			req.Header.Set("Content-Type", writer.FormDataContentType())
			w := httptest.NewRecorder()
			<-start
			r.ServeHTTP(w, req)
			results <- w
		}()
	}
	close(start)
	for range total {
		if w := <-results; w.Code != 200 {
			t.Errorf("upload failed: %s", w.Body.String())
		}
	}
	files, err := os.ReadDir(root + "/uploads/0")
	if err != nil || len(files) != total {
		t.Fatalf("expected %d unique images, got %d: %v", total, len(files), err)
	}
}

func TestFormAdminBoundary(t *testing.T) {
	r := gin.New()
	adm := r.Group("/admin/api", func(c *gin.Context) { c.Set("admin_role", "operator"); c.Next() })
	(&Handler{}).RegisterFormRoutes(r.Group("/api"), adm)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/1/export", "", 403},
		{"POST", "/1/submissions/2/void", "{}", 403},
		{"GET", "/0", "", 400},
		{"GET", "/1/submissions/0", "", 400},
		{"PATCH", "/1/submissions/3", `{"status":"void","admin_role":"super_admin"}`, 400},
		{"GET", "/1/submissions?from=invalid", "", 400},
		{"POST", "/1/publish", `{"revision":1}{}`, 400},
		{"POST", "", `{"draft":{"title":"` + strings.Repeat("x", 512<<10) + `"}}`, 400},
	} {
		req := httptest.NewRequest(tc.method, "/admin/api/forms"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s %s: %d %v", tc.method, tc.path, w.Code, w.Header())
		}
	}
}

func TestFormValidationErrorContract(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	formFailure(c, &service.FormError{Status: http.StatusBadRequest, Reason: "field_invalid", FieldID: "name", Message: "请输入称呼"})
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"data":{"reason":"field_invalid","field_id":"name"}`) {
		t.Fatal(w.Body.String())
	}
}
