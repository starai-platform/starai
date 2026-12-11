package service

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNormalizeResolution_case_canonical(t *testing.T) {
	got, ok := NormalizeResolution("1080P")
	if !ok || got != "1080p" {
		t.Fatalf("got %q ok=%v", got, ok)
	}
	if _, ok := NormalizeResolution("4k"); ok {
		t.Fatal("4k is not a tier resolution yet")
	}
}

func TestResolveDefaultTiers_usesConfiguredWhenPresent(t *testing.T) {
	configured := Entitlements{
		MaxResolution: "480p", WatermarkRequired: true, CommercialUse: false,
		MaxConcurrentJobs: 2, QueuePriority: QueuePriorityNormal, AllowedModelCodes: []string{},
	}
	rechargeCfg := Entitlements{
		MaxResolution: "1080p", WatermarkRequired: false, CommercialUse: true,
		MaxConcurrentJobs: 3, QueuePriority: QueuePriorityHigh, AllowedModelCodes: []string{"m1"},
	}
	free, recharge := ResolveDefaultTiers(configured, true, rechargeCfg, true)
	if free.MaxResolution != "480p" || free.MaxConcurrentJobs != 2 {
		t.Fatalf("free = %+v", free)
	}
	if recharge.MaxResolution != "1080p" || recharge.MaxConcurrentJobs != 3 || recharge.QueuePriority != QueuePriorityHigh {
		t.Fatalf("recharge = %+v", recharge)
	}
}

func TestResolveDefaultTiers_fallsBackWhenMissing(t *testing.T) {
	free, recharge := ResolveDefaultTiers(Entitlements{}, false, Entitlements{}, false)
	wantFree := DefaultFreeEntitlements()
	wantRecharge := DefaultRechargeEntitlements()
	if free.MaxResolution != wantFree.MaxResolution || free.MaxConcurrentJobs != wantFree.MaxConcurrentJobs {
		t.Fatalf("free fallback = %+v", free)
	}
	if recharge.MaxResolution != wantRecharge.MaxResolution || recharge.WatermarkRequired != wantRecharge.WatermarkRequired {
		t.Fatalf("recharge fallback = %+v", recharge)
	}
}

func TestResolutionExceeds_above_limit(t *testing.T) {
	exceeds, err := ResolutionExceeds("1080p", "720p")
	if err != nil || !exceeds {
		t.Fatalf("exceeds=%v err=%v", exceeds, err)
	}
	exceeds, err = ResolutionExceeds("720p", "720p")
	if err != nil || exceeds {
		t.Fatalf("equal should pass, exceeds=%v err=%v", exceeds, err)
	}
}

func TestModelAllowed_empty_whitelist_allows_any(t *testing.T) {
	if !ModelAllowed(nil, "seedance-2") {
		t.Fatal("empty whitelist must allow the model")
	}
	if ModelAllowed([]string{"seedance-2.0"}, "seedance-2.5") {
		t.Fatal("code outside the whitelist must be rejected")
	}
}

func TestMinTierForResolution_lowest_rank_that_fits(t *testing.T) {
	plans := []TierOption{
		{Code: "basic", Name: "Basic", Rank: 1, Enabled: true, MaxResolution: "720p"},
		{Code: "standard", Name: "Standard", Rank: 2, Enabled: true, MaxResolution: "1080p"},
		{Code: "pro", Name: "Pro", Rank: 3, Enabled: true, MaxResolution: "1080p"},
	}
	code, name, ok := MinTierForResolution(plans, "1080P")
	if !ok || code != "standard" || name != "Standard" {
		t.Fatalf("got %s %s ok=%v", code, name, ok)
	}
}

func TestResolutionLimitError_body(t *testing.T) {
	body := ResolutionLimitError("basic", "720p", "1080p", "standard", "Standard").HTTPBody()
	if body["error_code"] != TierErrResolution {
		t.Fatalf("code %v", body["error_code"])
	}
	if body["message"] != "1080p 需要 Standard 及以上" {
		t.Fatalf("message %v", body["message"])
	}
	details := body["details"].(map[string]any)
	if details["min_tier_code"] != "standard" || details["upgrade_path"] != "/app/plans" || details["limit"] != "720p" {
		t.Fatalf("details %#v", details)
	}
}

func TestEnforceSubmit_explicit_1080p_rejected_auto_capped(t *testing.T) {
	snap := snapshotFrom(TierCodeFree, TierSourceFree, "", "", DefaultFreeEntitlements(), time.Now().UTC(), nil)
	plans := []TierOption{{Code: "standard", Name: "Standard", Rank: 2, Enabled: true, MaxResolution: "1080p"}}
	_, err := EnforceSubmit(snap, plans, SubmitRequest{ModelCode: "seedance-2", RequestMode: "video", Resolution: "1080p", ResolutionExplicit: true})
	if err == nil || err.Code != TierErrResolution {
		t.Fatalf("explicit 1080p err=%v", err)
	}
	got, err := EnforceSubmit(snap, plans, SubmitRequest{ModelCode: "seedance-2", RequestMode: "video", Resolution: "1080p", ResolutionAutomatic: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Resolution != "720p" || got.ResolutionCappedFrom != "1080p" || !got.StripUpstreamWatermark {
		t.Fatalf("decision %#v", got)
	}
	image, err := EnforceSubmit(snap, plans, SubmitRequest{ModelCode: "img", RequestMode: "images", Resolution: "1080p", ResolutionExplicit: true})
	if err != nil || image.Resolution != "1080p" {
		t.Fatalf("image must ignore resolution, got %#v err=%v", image, err)
	}
}

func TestEnforceSubmit_model_outside_whitelist(t *testing.T) {
	ent := DefaultRechargeEntitlements()
	ent.AllowedModelCodes = []string{"seedance-2.0"}
	snap := snapshotFrom(TierCodeRecharge, TierSourceRecharge, "", "", ent, time.Now().UTC(), nil)
	_, err := EnforceSubmit(snap, nil, SubmitRequest{ModelCode: "seedance-2.5", RequestMode: "video", Resolution: "720p", ResolutionExplicit: true})
	if err == nil || err.Code != TierErrModel {
		t.Fatalf("err=%v", err)
	}
}

func TestDecideTier_override_beats_active_plan(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	pro := ResolvedPlan{Code: "pro", Name: "Pro", Entitlements: Entitlements{
		MaxResolution: "1080p", CommercialUse: true, MaxConcurrentJobs: 5, QueuePriority: QueuePriorityHigh, AllowedModelCodes: []string{},
	}}
	facts := ResolveFacts{
		Enabled: true, Now: now,
		Override:       &TierOverride{TierCode: "pro", ExpiresAt: now.Add(time.Hour), Reason: "试用"},
		Active:         &ResolvedPlan{Code: "basic", Name: "Basic", Entitlements: DefaultRechargeEntitlements()},
		HasRecharge:    true,
		Plans:          map[string]ResolvedPlan{"pro": pro},
		FreeConfigured: true, Free: DefaultFreeEntitlements(),
	}
	snap := DecideTier(facts)
	if snap.TierSource != TierSourceOverride || snap.TierCode != "pro" || snap.MaxConcurrentJobs != 5 {
		t.Fatalf("snap %#v", snap)
	}
	if snap.Override == nil || snap.Override.Reason != "试用" {
		t.Fatalf("override %#v", snap.Override)
	}
}

func TestDecideTier_expired_override_uses_active_plan(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	facts := ResolveFacts{
		Enabled: true, Now: now,
		Override: &TierOverride{TierCode: "pro", ExpiresAt: now},
		Active: &ResolvedPlan{Code: "basic", Name: "Basic", Entitlements: Entitlements{
			MaxResolution: "720p", MaxConcurrentJobs: 2, QueuePriority: QueuePriorityNormal, AllowedModelCodes: []string{},
		}},
		Plans: map[string]ResolvedPlan{},
	}
	snap := DecideTier(facts)
	if snap.TierSource != TierSourceSubscription || snap.TierCode != "basic" || snap.MaxConcurrentJobs != 2 {
		t.Fatalf("snap %#v", snap)
	}
}

func TestDecideTier_recharge_then_free_and_missing_override_plan(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	recharge := DecideTier(ResolveFacts{Enabled: true, Now: now, HasRecharge: true})
	if recharge.TierCode != TierCodeRecharge || recharge.WatermarkRequired {
		t.Fatalf("recharge %#v", recharge)
	}
	free := DecideTier(ResolveFacts{Enabled: true, Now: now})
	if free.TierCode != TierCodeFree || !free.WatermarkRequired || free.CommercialUse {
		t.Fatalf("free %#v", free)
	}
	missing := DecideTier(ResolveFacts{
		Enabled: true, Now: now,
		Override: &TierOverride{TierCode: "missing", ExpiresAt: now.Add(time.Hour)},
		Plans:    map[string]ResolvedPlan{},
	})
	if missing.TierCode != TierCodeFree || missing.TierSource != TierSourceFree {
		t.Fatalf("missing plan override must fail closed, got %#v", missing)
	}
}

func TestDecideTier_flag_off_is_unrestricted(t *testing.T) {
	snap := DecideTier(ResolveFacts{Enabled: false})
	if snap.TierSource != TierSourceDisabled || snap.MaxResolution != "1080p" || snap.WatermarkRequired || snap.MaxConcurrentJobs != 100 {
		t.Fatalf("snap %#v", snap)
	}
}

func TestParseEntitlements_watermark_alias_and_reject_bad_jobs(t *testing.T) {
	raw := []byte(`{"max_resolution":"720p","watermark":true,"commercial_use":false,"max_concurrent_jobs":1,"queue_priority":"normal","allowed_model_codes":[]}`)
	ent, err := ParseEntitlements(raw)
	if err != nil || !ent.WatermarkRequired {
		t.Fatalf("ent %#v err=%v", ent, err)
	}
	public, err := json.Marshal(ent.Public())
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(public) || ent.Public()["watermark"] != true {
		t.Fatalf("public %#v", ent.Public())
	}
	if _, err := ParseEntitlements([]byte(`{"max_resolution":"720p","watermark_required":false,"commercial_use":true,"max_concurrent_jobs":0,"queue_priority":"normal"}`)); err == nil {
		t.Fatal("zero concurrency must fail")
	}
}

func TestApplyAgentTierResolution_caps_and_strips_watermark(t *testing.T) {
	snap := snapshotFrom(TierCodeFree, TierSourceFree, "", "", DefaultFreeEntitlements(), time.Now().UTC(), nil)
	inputs := map[string]interface{}{"resolution": "1080P", "watermark": true}
	applyAgentTierResolution(snap, inputs)
	if inputs["resolution"] != "720p" {
		t.Fatalf("expected resolution capped to 720p, got %v", inputs["resolution"])
	}
	if inputs["resolution_capped_from"] != "1080p" {
		t.Fatalf("expected resolution_capped_from=1080p, got %v", inputs["resolution_capped_from"])
	}
	if inputs["watermark"] != false {
		t.Fatalf("expected watermark=false, got %v", inputs["watermark"])
	}
}

func TestConcurrencyLimitError_body(t *testing.T) {
	body := ConcurrencyLimitError("basic", 2, 2).HTTPBody()
	if body["error_code"] != TierErrConcurrency {
		t.Fatalf("code %v", body["error_code"])
	}
	details := body["details"].(map[string]any)
	if details["limit"] != 2 || details["active_jobs"] != 2 || details["upgrade_path"] != "/app/plans" {
		t.Fatalf("details %#v", details)
	}
}
