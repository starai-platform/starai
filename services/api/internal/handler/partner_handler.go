package handler

import "github.com/starai/api/internal/service"

// SetPartners enables the partner (代理) program endpoints.
func (h *Handler) SetPartners(p *service.PartnerService) { h.partners = p }
