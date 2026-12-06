package handler

import (
	"log"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/starai/api/internal/middleware"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/util"
)

// requestSiteBase returns the origin of the page that made the request. It is used for
// Stripe return URLs only when BASE_URL is not configured.
func requestSiteBase(c *gin.Context) string {
	for _, raw := range []string{c.GetHeader("Origin"), c.GetHeader("Referer")} {
		if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0]); proto == "http" || proto == "https" {
		scheme = proto
	}
	host := c.Request.Host
	if forwarded := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Host"), ",")[0]); forwarded != "" {
		host = forwarded
	}
	return scheme + "://" + host
}

func (h *Handler) subscriptionsReady(c *gin.Context) bool {
	if h.subscriptions == nil {
		util.Fail(c, 503, 503, "订阅功能未启用")
		return false
	}
	return true
}

// ListSubscriptionPlans returns the enabled plans for the pricing page. Stripe price ids
// are not exposed.
func (h *Handler) ListSubscriptionPlans(c *gin.Context) {
	if h.subscriptions == nil {
		util.OK(c, map[string]interface{}{"items": []interface{}{}})
		return
	}
	plans, err := h.subscriptions.ListPlans(c.Request.Context(), false, false)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{"items": plans})
}

// GetMySubscription returns the user's subscription with the plans they can switch to
// and the currency they are locked to.
func (h *Handler) GetMySubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	ctx := c.Request.Context()
	userID := c.GetInt64("user_id")
	pricing, err := h.subscriptions.Pricing(ctx, userID)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	sub, err := h.subscriptions.MySubscription(ctx, userID)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{
		"subscription":          sub,
		"plans":                 pricing.Plans,
		"locked_currency":       pricing.LockedCurrency,
		"has_open_subscription": pricing.HasOpen,
	})
}

func (h *Handler) StartSubscriptionCheckout(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	var req struct {
		PlanCode string `json:"plan_code"`
		Currency string `json:"currency"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.PlanCode) == "" {
		util.BadRequest(c, "参数错误")
		return
	}
	result, err := h.subscriptions.StartCheckout(c.Request.Context(), c.GetInt64("user_id"), req.PlanCode, req.Currency, requestSiteBase(c))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, result)
}

func (h *Handler) ChangeSubscriptionPlan(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	var req struct {
		PlanCode string `json:"plan_code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.PlanCode) == "" {
		util.BadRequest(c, "参数错误")
		return
	}
	sub, err := h.subscriptions.ChangePlan(c.Request.Context(), c.GetInt64("user_id"), req.PlanCode)
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, sub)
}

func (h *Handler) RevertSubscriptionChange(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	sub, err := h.subscriptions.RevertPendingChange(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, sub)
}

func (h *Handler) CancelSubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	sub, err := h.subscriptions.Cancel(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, sub)
}

func (h *Handler) ResumeSubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	sub, err := h.subscriptions.Resume(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, sub)
}

// SubscriptionPortal returns a Stripe Customer Portal link (payment methods and invoices).
func (h *Handler) SubscriptionPortal(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	link, err := h.subscriptions.PortalURL(c.Request.Context(), c.GetInt64("user_id"), requestSiteBase(c))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{"url": link})
}

// handleSubscriptionWebhook processes a Stripe subscription event. A processing failure
// answers 500 so that Stripe delivers the event again.
func (h *Handler) handleSubscriptionWebhook(c *gin.Context, raw []byte) {
	ctx := c.Request.Context()
	if err := h.subscriptions.VerifyWebhook(ctx, raw, c.GetHeader("Stripe-Signature")); err != nil {
		middleware.RecordPaymentWebhookRejected()
		util.BadRequest(c, err.Error())
		return
	}
	if err := h.subscriptions.HandleStripeEvent(ctx, raw); err != nil {
		log.Printf("stripe subscription webhook failed: %v", err)
		util.InternalError(c, "订阅事件处理失败，等待 Stripe 重试")
		return
	}
	util.OK(c, map[string]interface{}{"handled": true})
}

func (h *Handler) AdminListSubscriptionPlans(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	plans, err := h.subscriptions.ListPlans(c.Request.Context(), true, true)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{"items": plans})
}

// AdminUpsertSubscriptionPlan creates or updates a plan; each Stripe price is validated.
func (h *Handler) AdminUpsertSubscriptionPlan(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	var req service.PlanInput
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	plan, err := h.subscriptions.UpsertPlan(c.Request.Context(), req)
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	h.admin.LogOperation(c.Request.Context(), c.GetInt64("admin_id"), "upsert_subscription_plan", "subscription_plan", plan.Code,
		map[string]interface{}{"monthly_credits": plan.MonthlyCredits, "interval": plan.Interval, "enabled": plan.IsEnabled, "prices": plan.Prices})
	util.OK(c, plan)
}

func (h *Handler) AdminListSubscriptions(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := h.subscriptions.ListSubscriptions(c.Request.Context(), strings.TrimSpace(c.Query("status")), page, pageSize)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func (h *Handler) AdminGetSubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	sub, events, err := h.subscriptions.AdminSubscription(c.Request.Context(), c.Param("id"))
	if err != nil {
		util.NotFound(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{"subscription": sub, "events": events})
}

// AdminResyncSubscription refreshes a subscription from Stripe and grants missed credits.
func (h *Handler) AdminResyncSubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	sub, err := h.subscriptions.AdminResync(c.Request.Context(), c.Param("id"))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	h.admin.LogOperation(c.Request.Context(), c.GetInt64("admin_id"), "resync_subscription", "subscription", c.Param("id"), nil)
	util.OK(c, sub)
}
