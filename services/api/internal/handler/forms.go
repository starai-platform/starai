package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/starai/api/internal/middleware"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/util"
)

func (h *Handler) RegisterFormRoutes(api, adm *gin.RouterGroup) {
	noStore := func(c *gin.Context) { c.Header("Cache-Control", "private, no-store"); c.Next() }
	public := api.Group("/f/:code", noStore)
	public.GET("", middleware.RateLimit(h.cache, "form-view", 120, time.Minute, middleware.ClientIPIdentity), h.publicForm)
	public.POST("/submissions",
		middleware.RateLimit(h.cache, "form-submit-ip", 40, time.Minute, middleware.ClientIPIdentity),
		func(c *gin.Context) { c.Set("user_id", h.optionalUserID(c)); c.Next() },
		middleware.RateLimit(h.cache, "form-submit", 10, time.Minute, func(c *gin.Context) string {
			return c.Param("code") + ":" + middleware.UserIdentity(c)
		}), h.submitForm)
	group := adm.Group("/forms", noStore)
	group.GET("", h.listForms)
	group.POST("", h.saveForm)
	byID := group.Group("/:id", func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id < 1 {
			util.BadRequest(c, "无效表单")
			c.Abort()
			return
		}
		c.Set("form_id", id)
		c.Next()
	})
	byID.GET("", h.getForm)
	byID.GET("/channel", h.formChannel)
	byID.PATCH("", h.saveForm)
	for _, action := range []string{"publish", "copy", "pause", "resume", "archive"} {
		byID.POST("/"+action, func(c *gin.Context) { h.formAction(c, action) })
	}
	super := middleware.RequireAdminRole("super_admin")
	byID.GET("/submissions", h.listSubmissions)
	byID.GET("/export", super, h.exportSubmissions)
	byID.GET("/submissions/:sid", h.getSubmission)
	byID.PATCH("/submissions/:sid", h.updateSubmission)
	byID.POST("/submissions/:sid/void", super, h.voidSubmission)
}

func (h *Handler) formChannel(c *gin.Context) {
	source, err := h.ops.FormChannelSource(c.Request.Context(), c.GetInt64("form_id"), strings.TrimSpace(c.Query("name")))
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, gin.H{"source": source})
}

func formFailure(c *gin.Context, err error) {
	var problem *service.FormError
	switch {
	case errors.As(err, &problem):
		util.FailWithData(c, problem.Status, problem.Status, problem.Message, problem)
	case errors.Is(err, pgx.ErrNoRows):
		util.NotFound(c, "表单或报名记录不存在")
	default:
		util.InternalError(c, "表单操作失败，请稍后重试")
	}
}
func formJSON(c *gin.Context, target any, maxBytes int64) bool {
	if c.ContentType() != "application/json" {
		util.BadRequest(c, "请提交 JSON 数据")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		util.BadRequest(c, "请求内容超限或格式无效")
		return false
	}
	return true
}

const formGuestCookie = "starai_form_guest"

func (h *Handler) publicForm(c *gin.Context) {
	uid := h.optionalUserID(c)
	view, err := h.ops.PublicForm(c.Request.Context(), c.Param("code"), uid)
	if err != nil {
		formFailure(c, err)
		return
	}
	if uid == 0 && view.Design.Rules.Access == "public" {
		visitor, _ := c.Cookie(formGuestCookie)
		if uuid.Validate(visitor) != nil {
			secure := strings.EqualFold(h.cfg.AppEnv, "production") || c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
			c.SetSameSite(http.SameSiteLaxMode)
			c.SetCookie(formGuestCookie, uuid.NewString(), 0, "/api/f", "", secure, true)
		}
	}
	util.OK(c, view)
}
func (h *Handler) submitForm(c *gin.Context) {
	var in service.FormSubmitInput
	if !formJSON(c, &in, 256<<10) {
		return
	}
	in.IdempotencyKey = c.GetHeader("Idempotency-Key")
	in.UserID = c.GetInt64("user_id")
	if cookie, e := c.Cookie(formGuestCookie); e == nil && uuid.Validate(cookie) == nil {
		in.GuestID = cookie
	}
	receipt, err := h.ops.SubmitForm(c.Request.Context(), c.Param("code"), in, func() bool {
		return h.captcha != nil && h.captcha.Verify(c.Request.Context(), in.CaptchaID, in.CaptchaCode)
	})
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, receipt)
}

func (h *Handler) formAudit(c *gin.Context, action string, id int64, err error) {
	detail := map[string]any{"success": err == nil}
	if sid := c.Param("sid"); sid != "" {
		detail["submission_id"] = sid
	}
	h.admin.LogOperation(c.Request.Context(), c.GetInt64("admin_id"), action, "form", strconv.FormatInt(id, 10), detail)
}

func formPagination(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	if size < 1 {
		size = 20
	}
	size = min(size, 200)
	return size, (min(max(1, page), 10000000) - 1) * size
}
func (h *Handler) listForms(c *gin.Context) {
	limit, offset := formPagination(c)
	items, total, err := h.ops.ListForms(c.Request.Context(), strings.TrimSpace(c.Query("q")), c.Query("status"), limit, offset)
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, gin.H{"items": items, "total": total})
}
func (h *Handler) getForm(c *gin.Context) {
	f, err := h.ops.AdminForm(c.Request.Context(), c.GetInt64("form_id"))
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, f)
}
func (h *Handler) saveForm(c *gin.Context) {
	var in service.FormDraftInput
	if !formJSON(c, &in, 512<<10) {
		return
	}
	id := c.GetInt64("form_id")
	f, err := h.ops.SaveForm(c.Request.Context(), id, c.GetInt64("admin_id"), in)
	if f != nil {
		id = f.ID
	}
	h.formAudit(c, "save_form", id, err)
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, f)
}
func (h *Handler) formAction(c *gin.Context, action string) {
	var input struct {
		Revision int `json:"revision"`
	}
	if action == "publish" && !formJSON(c, &input, 1024) {
		return
	}
	id := c.GetInt64("form_id")
	f, err := h.ops.FormAction(c.Request.Context(), id, c.GetInt64("admin_id"), action, input.Revision)
	if f != nil {
		id = f.ID
	}
	h.formAudit(c, action+"_form", id, err)
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, f)
}

func submissionFilter(c *gin.Context) (service.SubmissionFilter, bool) {
	filter := service.SubmissionFilter{FormID: c.GetInt64("form_id"), Status: c.Query("status"), Source: c.Query("source"), Query: strings.TrimSpace(c.Query("q")), SearchAnswers: c.GetString("admin_role") == "super_admin"}
	filter.Limit, filter.Offset = formPagination(c)
	if v := c.Query("version"); v != "" {
		num, err := strconv.Atoi(v)
		if err != nil || num < 0 || num > 2147483647 {
			util.BadRequest(c, "版本无效")
			return filter, false
		}
		filter.Version = num
	}
	if ids := c.Query("fields"); ids != "" {
		filter.Fields = strings.Split(ids, ",")
	}
	for k, dst := range map[string]**time.Time{"from": &filter.From, "to": &filter.To} {
		if raw := c.Query(k); raw != "" {
			value, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				util.BadRequest(c, "日期范围无效")
				return filter, false
			}
			*dst = &value
		}
	}
	return filter, true
}

func (h *Handler) listSubmissions(c *gin.Context) {
	filter, ok := submissionFilter(c)
	if !ok {
		return
	}
	page, err := h.ops.FormSubmissions(c.Request.Context(), filter)
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, page)
}
func (h *Handler) exportSubmissions(c *gin.Context) {
	filter, ok := submissionFilter(c)
	if !ok {
		return
	}
	c.Header("Content-Disposition", `attachment; filename="form-`+c.Param("id")+`.csv"`)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	err := h.ops.ExportFormSubmissions(c.Request.Context(), filter, c.Writer)
	h.formAudit(c, "export_form", filter.FormID, err)
	if err != nil && !c.Writer.Written() {
		c.Writer.Header().Del("Content-Disposition")
		c.Writer.Header().Del("Content-Type")
		formFailure(c, err)
	}
}
func submissionID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("sid"), 10, 64)
	if err != nil || id <= 0 {
		util.BadRequest(c, "记录编号无效")
		return 0, false
	}
	return id, true
}
func (h *Handler) getSubmission(c *gin.Context) {
	sid, ok := submissionID(c)
	if !ok {
		return
	}
	id := c.GetInt64("form_id")
	plain := c.GetString("admin_role") == "super_admin"
	entry, err := h.ops.GetFormSubmission(c.Request.Context(), id, sid, plain)
	if plain {
		h.formAudit(c, "read_form_submission", id, err)
	}
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, entry)
}
func (h *Handler) updateSubmission(c *gin.Context) {
	sid, ok := submissionID(c)
	if !ok {
		return
	}
	var input struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !formJSON(c, &input, 16<<10) {
		return
	}
	id := c.GetInt64("form_id")
	err := h.ops.UpdateFormSubmission(c.Request.Context(), id, sid, c.GetInt64("admin_id"), input.Status, input.Note)
	h.formAudit(c, "update_form_submission", id, err)
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, gin.H{"ok": true})
}
func (h *Handler) voidSubmission(c *gin.Context) {
	sid, ok := submissionID(c)
	if !ok {
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if !formJSON(c, &input, 4096) {
		return
	}
	id := c.GetInt64("form_id")
	err := h.ops.VoidFormSubmission(c.Request.Context(), id, sid, c.GetInt64("admin_id"), input.Reason)
	h.formAudit(c, "void_form_submission", id, err)
	if err != nil {
		formFailure(c, err)
		return
	}
	util.OK(c, gin.H{"ok": true})
}
