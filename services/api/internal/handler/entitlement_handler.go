package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/util"
)

func (h *Handler) SetEntitlements(e *service.EntitlementService) {
	h.entitlements = e
}

func writeTierOrBadRequest(c *gin.Context, err error) {
	var tierErr *service.EntitlementError
	if errors.As(err, &tierErr) {
		c.JSON(http.StatusForbidden, tierErr.HTTPBody())
		return
	}
	util.BadRequest(c, err.Error())
}

// GetMyEntitlements returns the caller's resolved tier, limits, and active job count.
func (h *Handler) GetMyEntitlements(c *gin.Context) {
	if h.entitlements == nil {
		util.InternalError(c, "权益服务未启用")
		return
	}
	userID := c.GetInt64("user_id")
	snap, err := h.entitlements.Resolve(c.Request.Context(), userID)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	active, err := h.entitlements.ActiveJobs(c.Request.Context(), userID)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	resp := map[string]any{
		"tier_code":    snap.TierCode,
		"tier_source":  snap.TierSource,
		"plan_code":    snap.PlanCode,
		"plan_name":    snap.PlanName,
		"entitlements": snap.Entitlements().Public(),
		"usage": map[string]any{
			"active_jobs":         active,
			"max_concurrent_jobs": snap.MaxConcurrentJobs,
		},
		"override": snap.Override,
	}
	util.OK(c, resp)
}

func (h *Handler) AdminGetUserEntitlements(c *gin.Context) {
	if h.entitlements == nil {
		util.InternalError(c, "权益服务未启用")
		return
	}
	userID, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || userID <= 0 {
		util.BadRequest(c, "用户 ID 无效")
		return
	}
	snap, err := h.entitlements.Resolve(c.Request.Context(), userID)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	active, err := h.entitlements.ActiveJobs(c.Request.Context(), userID)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	util.OK(c, map[string]any{
		"tier_code":    snap.TierCode,
		"tier_source":  snap.TierSource,
		"plan_code":    snap.PlanCode,
		"plan_name":    snap.PlanName,
		"entitlements": snap.Entitlements().Public(),
		"usage": map[string]any{
			"active_jobs":         active,
			"max_concurrent_jobs": snap.MaxConcurrentJobs,
		},
		"override": snap.Override,
	})
}

func (h *Handler) AdminSetUserTierOverride(c *gin.Context) {
	if h.entitlements == nil {
		util.InternalError(c, "权益服务未启用")
		return
	}
	userID, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || userID <= 0 {
		util.BadRequest(c, "用户 ID 无效")
		return
	}
	var req struct {
		TierCode  string `json:"tier_code"`
		ExpiresAt string `json:"expires_at"`
		Reason    string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "请求参数格式错误")
		return
	}
	expiresAt, err := time.Parse(time.RFC3339, strings.TrimSpace(req.ExpiresAt))
	if err != nil {
		util.BadRequest(c, "截止时间需为 RFC3339 格式")
		return
	}
	adminID := c.GetInt64("admin_id")
	if err := h.entitlements.SetUserOverride(c.Request.Context(), userID, req.TierCode, expiresAt, req.Reason, adminID); err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	if h.admin != nil {
		h.admin.LogOperation(c.Request.Context(), adminID, "tier_override_set", "user", strconv.FormatInt(userID, 10), map[string]any{
			"tier_code":  strings.TrimSpace(req.TierCode),
			"expires_at": expiresAt.UTC().Format(time.RFC3339),
			"reason":     strings.TrimSpace(req.Reason),
		})
	}
	util.OK(c, map[string]any{"user_id": userID, "tier_code": strings.TrimSpace(req.TierCode), "expires_at": expiresAt.UTC().Format(time.RFC3339)})
}

func (h *Handler) AdminClearUserTierOverride(c *gin.Context) {
	if h.entitlements == nil {
		util.InternalError(c, "权益服务未启用")
		return
	}
	userID, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || userID <= 0 {
		util.BadRequest(c, "用户 ID 无效")
		return
	}
	adminID := c.GetInt64("admin_id")
	if err := h.entitlements.ClearUserOverride(c.Request.Context(), userID); err != nil {
		util.InternalError(c, err.Error())
		return
	}
	if h.admin != nil {
		h.admin.LogOperation(c.Request.Context(), adminID, "tier_override_clear", "user", strconv.FormatInt(userID, 10), nil)
	}
	util.OK(c, nil)
}
