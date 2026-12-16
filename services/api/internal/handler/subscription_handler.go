package handler

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/util"
)

// requestSiteBase returns the origin of the page that made the request. It is used for
// payment return URLs only when BASE_URL is not configured.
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
		util.Fail(c, 503, 503, "套餐功能未启用")
		return false
	}
	return true
}

// ListSubscriptionPlans returns the enabled plans, platform payment currency, and the
// free/recharge default entitlements used by the public comparison table.
func (h *Handler) ListSubscriptionPlans(c *gin.Context) {
	if h.subscriptions == nil {
		free, recharge := service.DefaultFreeEntitlements(), service.DefaultRechargeEntitlements()
		util.OK(c, map[string]interface{}{
			"items": []interface{}{}, "currency": "",
			"default_tiers": map[string]service.Entitlements{"free": free, "recharge": recharge},
		})
		return
	}
	plans, err := h.subscriptions.ListPlans(c.Request.Context(), false)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	cfg, _ := h.payment.ProviderConfig(c.Request.Context())
	free, recharge := service.DefaultFreeEntitlements(), service.DefaultRechargeEntitlements()
	if h.entitlements != nil {
		free, recharge = h.entitlements.DefaultTierCatalog(c.Request.Context())
	}
	util.OK(c, map[string]interface{}{
		"items": plans, "currency": cfg.Currency,
		"default_tiers": map[string]service.Entitlements{"free": free, "recharge": recharge},
	})
}

// GetMySubscription returns the user's current plan, queued purchases, grants, purchase
// preview dates and upgrade quotes.
func (h *Handler) GetMySubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	view, err := h.subscriptions.MyPlan(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	util.OK(c, view)
}

// planOrderMode applies the recharge rules to plan orders: online payment must be
// enabled, and the mock channel is used only where mockPaymentAllowed permits it.
func (h *Handler) planOrderMode(c *gin.Context, channel string) (mock bool, ok bool) {
	cfg, _ := h.wallet.GetPaymentConfig(c.Request.Context())
	if enabled, isBool := cfg["payment_enabled"].(bool); !isBool || !enabled {
		util.Forbidden(c, "在线支付未开启")
		return false, false
	}
	if mockPaymentAllowed(h.cfg.AppEnv) && (channel == "" || channel == "mock") {
		return true, true
	}
	switch channel {
	case "mock":
		util.Forbidden(c, "当前运行环境不支持模拟支付")
		return false, false
	case "", "generic", "stripe", "paypal":
		return false, true
	}
	util.BadRequest(c, "不支持的支付渠道")
	return false, false
}

func (h *Handler) notifyPlanOrder(c *gin.Context, userID int64, orderType, planName string) {
	title, typ := "套餐购买成功", service.NotificationPlanPurchased
	if orderType == service.OrderTypePlanUpgrade {
		title, typ = "套餐升级成功", service.NotificationPlanUpgraded
	}
	_ = h.ops.CreateNotification(c.Request.Context(), userID, title, planName, typ)
}

// CreateSubscriptionOrder creates the payment order for buying a plan (monthly or annual).
func (h *Handler) CreateSubscriptionOrder(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	var req struct {
		PlanCode string `json:"plan_code"`
		Term     string `json:"term"`
		Channel  string `json:"channel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.PlanCode) == "" {
		util.BadRequest(c, "参数错误")
		return
	}
	mock, ok := h.planOrderMode(c, req.Channel)
	if !ok {
		return
	}
	userID := c.GetInt64("user_id")
	payCtx := service.WithPaymentLocale(c.Request.Context(), requestContentLocale(c))
	order, err := h.subscriptions.CreatePlanOrder(payCtx, userID, req.PlanCode, strings.TrimSpace(req.Term), mock, requestSiteBase(c))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	if order.Status == "paid" {
		h.notifyPlanOrder(c, userID, order.OrderType, order.PlanName)
	}
	util.Created(c, order)
}

// CreateSubscriptionUpgradeOrder creates the payment order that upgrades the current plan.
func (h *Handler) CreateSubscriptionUpgradeOrder(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	var req struct {
		PlanCode string `json:"plan_code"`
		Channel  string `json:"channel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.PlanCode) == "" {
		util.BadRequest(c, "参数错误")
		return
	}
	mock, ok := h.planOrderMode(c, req.Channel)
	if !ok {
		return
	}
	userID := c.GetInt64("user_id")
	payCtx := service.WithPaymentLocale(c.Request.Context(), requestContentLocale(c))
	order, err := h.subscriptions.CreateUpgradeOrder(payCtx, userID, req.PlanCode, mock, requestSiteBase(c))
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	if order.Status == "paid" {
		h.notifyPlanOrder(c, userID, order.OrderType, order.PlanName)
	}
	util.Created(c, order)
}

func (h *Handler) AdminListSubscriptionPlans(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	plans, err := h.subscriptions.ListPlans(c.Request.Context(), true)
	if err != nil {
		util.InternalError(c, err.Error())
		return
	}
	cfg, _ := h.payment.ProviderConfig(c.Request.Context())
	util.OK(c, map[string]interface{}{"items": plans, "currency": cfg.Currency})
}

// AdminUpsertSubscriptionPlan creates or updates a plan by code.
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
		map[string]interface{}{"monthly_credits": plan.MonthlyCredits, "monthly_price": plan.MonthlyPrice,
			"annual_price": plan.AnnualPrice, "tier_rank": plan.TierRank, "enabled": plan.IsEnabled})
	util.OK(c, plan)
}

// AdminListSubscriptions lists plan purchases (status: active, queued, ended or all).
func (h *Handler) AdminListSubscriptions(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	status := strings.TrimSpace(c.Query("status"))
	if status == "all" {
		status = ""
	}
	items, total, err := h.subscriptions.ListPurchases(c.Request.Context(), status, c.Query("q"), page, pageSize)
	if err != nil {
		util.BadRequest(c, err.Error())
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": pageSize})
}

// AdminGetSubscription returns a purchase with its monthly grants and payment orders.
func (h *Handler) AdminGetSubscription(c *gin.Context) {
	if !h.subscriptionsReady(c) {
		return
	}
	detail, err := h.subscriptions.PurchaseDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		util.NotFound(c, err.Error())
		return
	}
	util.OK(c, detail)
}
