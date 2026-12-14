package handler

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/util"
)

func (h *Handler) logPartnerOp(c *gin.Context, action, targetType, targetID string, detail map[string]interface{}) {
	if h.admin != nil {
		h.admin.LogOperation(c.Request.Context(), c.GetInt64("admin_id"), action, targetType, targetID, detail)
	}
}

func (h *Handler) AdminListPartners(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	level, _ := strconv.Atoi(c.Query("level"))
	items, total, err := h.partners.AdminListPartners(c.Request.Context(), service.AdminPartnerFilter{
		Level: level, Status: c.Query("status"), Search: c.Query("search"), ParentID: c.Query("parent"), Page: page, PageSize: size})
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) AdminCreatePartner(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Account     string  `json:"account"` // user public id or e-mail
		Name        string  `json:"name"`
		RatePercent float64 `json:"rate_percent"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	p, err := h.partners.AdminCreateTopPartner(c.Request.Context(), req.Account, req.Name, percentToBP(req.RatePercent))
	if err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "create_partner", "partner", p.PublicID, map[string]interface{}{"account": req.Account, "name": p.Name, "rate_percent": p.RatePercent})
	util.OK(c, p)
}

func (h *Handler) AdminGetPartner(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	d, err := h.partners.AdminPartnerDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, d)
}

func (h *Handler) AdminUpdatePartnerRate(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		RatePercent *float64 `json:"rate_percent"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.RatePercent == nil {
		util.BadRequest(c, "请填写比例")
		return
	}
	p, old, err := h.partners.AdminUpdateRate(c.Request.Context(), c.Param("id"), percentToBP(*req.RatePercent), c.GetInt64("admin_id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "update_partner_rate", "partner", p.PublicID, map[string]interface{}{"old_percent": float64(old) / 100, "new_percent": p.RatePercent})
	util.OK(c, p)
}

func (h *Handler) AdminStopPartner(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		StopType string `json:"stop_type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	if err := h.partners.AdminStop(c.Request.Context(), c.Param("id"), req.StopType); err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "stop_partner", "partner", c.Param("id"), map[string]interface{}{"stop_type": req.StopType})
	util.OK(c, nil)
}

func (h *Handler) AdminAdjustPartner(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
		Reason string  `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	if err := h.partners.AdminAdjust(c.Request.Context(), c.Param("id"), req.Amount, req.Reason, c.GetInt64("admin_id")); err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "adjust_partner", "partner", c.Param("id"), map[string]interface{}{"amount": req.Amount, "reason": req.Reason})
	util.OK(c, nil)
}

func (h *Handler) AdminPartnerUsers(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	items, total, err := h.partners.AdminUsers(c.Request.Context(), c.Param("id"), c.Query("flagged") == "1", page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) AdminPartnerStats(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	r, ok := statsRange(c)
	if !ok {
		return
	}
	stats, err := h.partners.AdminStats(c.Request.Context(), c.Param("id"), r, c.DefaultQuery("granularity", "day"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, stats)
}

func (h *Handler) AdminPartnerCommissions(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	items, total, err := h.partners.AdminCommissions(c.Request.Context(), c.Query("partner"), c.Query("status"), c.Query("order_no"), page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) AdminPartnerOrderRefunds(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	amount, items, err := h.partners.AdminOrderRefunds(c.Request.Context(), c.Query("order_no"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"order_amount": amount, "items": items})
}

func (h *Handler) AdminRegisterPartnerRefund(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		OrderNo string  `json:"order_no"`
		Amount  float64 `json:"amount"`
		Note    string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	res, err := h.partners.RegisterRefund(c.Request.Context(), req.OrderNo, req.Amount, c.GetInt64("admin_id"), req.Note)
	if err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "register_partner_refund", "order", req.OrderNo, map[string]interface{}{"amount": req.Amount, "note": req.Note,
		"reduced": res.Reduced, "clawed_back": res.ClawedBack})
	util.OK(c, res)
}

func (h *Handler) AdminPartnerStatements(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	page, size := pageArgs(c)
	items, total, err := h.partners.AdminStatements(c.Request.Context(), c.Query("partner"), c.Query("status"), c.Query("period"), page, size)
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"items": items, "total": total, "page": page, "page_size": size})
}

func (h *Handler) AdminPartnerStatement(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	d, err := h.partners.AdminStatement(c.Request.Context(), c.Param("id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, d)
}

func (h *Handler) AdminApprovePartnerStatement(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	if err := h.partners.ApproveStatement(c.Request.Context(), c.Param("id"), c.GetInt64("admin_id")); err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "approve_partner_statement", "partner_statement", c.Param("id"), nil)
	util.OK(c, nil)
}

func (h *Handler) AdminExportPartnerStatement(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	name, data, err := h.partners.StatementCSV(c.Request.Context(), c.Param("id"))
	if err != nil {
		partnerFail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}

// AdminRunPartnerSettlement runs the settlement now. It only settles last month, and only
// once the configured settlement day has come.
func (h *Handler) AdminRunPartnerSettlement(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	n, err := h.partners.RunSettlement(c.Request.Context())
	if err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "run_partner_settlement", "partner_statement", "", map[string]interface{}{"created": n})
	util.OK(c, map[string]int{"created": n})
}

func (h *Handler) AdminGetPartnerSettings(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	st, err := h.partners.Settings(c.Request.Context())
	if err != nil {
		partnerFail(c, err)
		return
	}
	util.OK(c, map[string]interface{}{"default_rate_percent": float64(st.DefaultRateBP) / 100, "settlement_day": st.SettlementDay,
		"statement_requires_approval": st.StatementRequiresApproval})
}

func (h *Handler) AdminUpdatePartnerSettings(c *gin.Context) {
	if !h.partnersReady(c) {
		return
	}
	var req struct {
		DefaultRatePercent        float64 `json:"default_rate_percent"`
		SettlementDay             int     `json:"settlement_day"`
		StatementRequiresApproval bool    `json:"statement_requires_approval"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		util.BadRequest(c, "参数错误")
		return
	}
	old, _ := h.partners.Settings(c.Request.Context())
	st, err := h.partners.UpdateSettings(c.Request.Context(), service.PartnerSettings{DefaultRateBP: percentToBP(req.DefaultRatePercent),
		SettlementDay: req.SettlementDay, StatementRequiresApproval: req.StatementRequiresApproval})
	if err != nil {
		partnerFail(c, err)
		return
	}
	h.logPartnerOp(c, "update_partner_settings", "system_config", "partner", map[string]interface{}{
		"old": map[string]interface{}{"default_rate_percent": float64(old.DefaultRateBP) / 100, "settlement_day": old.SettlementDay, "statement_requires_approval": old.StatementRequiresApproval},
		"new": map[string]interface{}{"default_rate_percent": float64(st.DefaultRateBP) / 100, "settlement_day": st.SettlementDay, "statement_requires_approval": st.StatementRequiresApproval}})
	util.OK(c, nil)
}
