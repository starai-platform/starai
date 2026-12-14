package handler

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/util"
)

// SetPartners enables the partner (代理) program endpoints.
func (h *Handler) SetPartners(p *service.PartnerService) { h.partners = p }

func (h *Handler) partnersReady(c *gin.Context) bool {
	if h.partners == nil {
		util.Fail(c, 503, 503, "代理功能未启用")
		return false
	}
	return true
}

// partnerFail maps partner service errors to responses.
func partnerFail(c *gin.Context, err error) {
	var ue *service.PartnerUserError
	switch {
	case errors.As(err, &ue):
		util.BadRequest(c, ue.Msg)
	case errors.Is(err, service.ErrNotPartner), errors.Is(err, service.ErrPartnerForbidden):
		util.Forbidden(c, err.Error())
	case errors.Is(err, service.ErrPartnerNotFound):
		util.NotFound(c, err.Error())
	default:
		util.InternalError(c, err.Error())
	}
}

func percentToBP(p float64) int { return int(math.Round(p * 100)) }

func pageArgs(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	return page, size
}

// statsRange reads from/to (YYYY-MM-DD, to inclusive, UTC). The default is the last 30 days.
func statsRange(c *gin.Context) (service.StatsRange, bool) {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	r := service.StatsRange{From: today.AddDate(0, 0, -29), To: today.AddDate(0, 0, 1)}
	if v := strings.TrimSpace(c.Query("from")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			util.BadRequest(c, "开始日期格式应为 YYYY-MM-DD")
			return r, false
		}
		r.From = t
	}
	if v := strings.TrimSpace(c.Query("to")); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			util.BadRequest(c, "结束日期格式应为 YYYY-MM-DD")
			return r, false
		}
		r.To = t.AddDate(0, 0, 1)
	}
	return r, true
}

// ---- partner centre (signed-in users) ----

func (h *Handler) PartnerMe(c *gin.Context) {
	if h.partners == nil {
		util.OK(c, service.PartnerView{})
		return
	}
	v, err := h.partners.Me(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, v)
}

func (h *Handler) PartnerCodes(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	items, err := h.partners.PortalCodes(c.Request.Context(), c.GetInt64("user_id"), c.Query("partner"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items})
}

func (h *Handler) PartnerCreateCode(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Partner string `json:"partner"`
		Code    string `json:"code"`
		Label   string `json:"label"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	item, err := h.partners.PortalCreateCode(c.Request.Context(), c.GetInt64("user_id"), req.Partner, req.Code, req.Label)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, item)
}

func codeIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		util.BadRequest(c, "推广码不存在")
		return 0, false
	}
	return id, true
}

func (h *Handler) PartnerUpdateCode(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	id, ok := codeIDParam(c)
	if !ok {
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	if err := h.partners.PortalUpdateCode(c.Request.Context(), c.GetInt64("user_id"), id, req.Label); err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, nil)
}

func (h *Handler) PartnerDisableCode(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	id, ok := codeIDParam(c)
	if !ok {
		return
	}
	if err := h.partners.PortalDisableCode(c.Request.Context(), c.GetInt64("user_id"), id); err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, nil)
}

func (h *Handler) PartnerSubs(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	items, err := h.partners.PortalSubs(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items})
}

func (h *Handler) PartnerCreateSub(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Name        string  `json:"name"`
		RatePercent float64 `json:"rate_percent"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	item, err := h.partners.PortalCreateSub(c.Request.Context(), c.GetInt64("user_id"), req.Name, percentToBP(req.RatePercent))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, item)
}

func (h *Handler) PartnerUpdateSub(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Name        string   `json:"name"`
		RatePercent *float64 `json:"rate_percent"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	var bp *int
	if req.RatePercent != nil {
		v := percentToBP(*req.RatePercent)
		bp = &v
	}
	item, err := h.partners.PortalUpdateSub(c.Request.Context(), c.GetInt64("user_id"), c.Param("id"), req.Name, bp)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, item)
}

func (h *Handler) PartnerSubInvite(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	token, err := h.partners.PortalInvite(c.Request.Context(), c.GetInt64("user_id"), c.Param("id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]string{"token": token, "path": "/app/partner/join?token=" + token})
}

func (h *Handler) PartnerStopSub(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	if err := h.partners.PortalStopSub(c.Request.Context(), c.GetInt64("user_id"), c.Param("id")); err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, nil)
}

func (h *Handler) PartnerStats(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	r, ok := statsRange(c)
	if !ok {
		return
	}
	stats, err := h.partners.Stats(c.Request.Context(), c.GetInt64("user_id"), c.Query("partner"), r, c.DefaultQuery("granularity", "day"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, stats)
}

func (h *Handler) PartnerUsers(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	items, total, err := h.partners.PortalUsers(c.Request.Context(), c.GetInt64("user_id"), c.Query("partner"), page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) PartnerCommissions(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	items, total, err := h.partners.PortalCommissions(c.Request.Context(), c.GetInt64("user_id"), c.Query("partner"), c.Query("status"), page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) PartnerStatements(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	items, total, err := h.partners.PortalStatements(c.Request.Context(), c.GetInt64("user_id"), c.Query("partner"), page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) PartnerStatement(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	d, err := h.partners.PortalStatement(c.Request.Context(), c.GetInt64("user_id"), c.Param("id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, d)
}

func (h *Handler) PartnerBalance(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	d, err := h.partners.PortalBalance(c.Request.Context(), c.GetInt64("user_id"), c.Query("partner"), page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, d)
}

func (h *Handler) PartnerDescribeInvite(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	info, err := h.partners.DescribeInvite(c.Request.Context(), c.Param("token"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, info)
}

func (h *Handler) PartnerAcceptInvite(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		util.BadRequest(c, "邀请链接无效或已失效")
		return
	}
	p, err := h.partners.AcceptInvite(c.Request.Context(), c.GetInt64("user_id"), req.Token)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, p)
}

func (h *Handler) PartnerBackfillStatus(c *gin.Context) {
	if h.partners == nil {
		util.OK(c, service.BackfillStatus{})
		return
	}
	st, err := h.partners.BackfillStatus(c.Request.Context(), c.GetInt64("user_id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, st)
}

func (h *Handler) PartnerBackfill(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	ctx := service.WithClientIP(c.Request.Context(), c.ClientIP())
	if err := h.partners.Backfill(ctx, c.GetInt64("user_id"), req.Code); err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, nil)
}
