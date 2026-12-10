package main

import (
	"strings"
	"testing"
)

func TestParseWorkerQueueWeights_defaults_and_override(t *testing.T) {
	def := parseWorkerQueueWeights(nil)
	if def["image_priority"] != 6 || def["image"] != 3 || def["workflow_priority"] != 6 || def["workflow"] != 3 || def["default"] != 1 {
		t.Fatalf("unexpected defaults: %#v", def)
	}
	custom := parseWorkerQueueWeights([]byte(`{"image_priority":10,"image":2,"default":0}`))
	if custom["image_priority"] != 10 || custom["image"] != 2 || custom["default"] != 1 {
		t.Fatalf("unexpected custom weights: %#v", custom)
	}
}

func TestBuildVideoWatermarkArgs_logo_and_text_fallback(t *testing.T) {
	withLogo := buildVideoWatermarkArgs("in.mp4", "out.mp4", workerWatermarkConfig{LogoPath: "/assets/logo.png", MarginPx: 20, Opacity: 0.6})
	joined := strings.Join(withLogo, " ")
	if !strings.Contains(joined, "overlay=W-w-20:H-h-20") || !strings.Contains(joined, "colorchannelmixer=aa=0.60") {
		t.Fatalf("unexpected logo args: %s", joined)
	}
	textOnly := buildVideoWatermarkArgs("in.mp4", "out.mp4", workerWatermarkConfig{MarginPx: 24, Opacity: 0.55})
	joinedText := strings.Join(textOnly, " ")
	if !strings.Contains(joinedText, "drawtext=text='StarAI'") || !strings.Contains(joinedText, "x=w-tw-24:y=h-th-24") {
		t.Fatalf("unexpected text args: %s", joinedText)
	}
}

func TestApplyTierWorkMetadata_sets_flags_and_skips_nil(t *testing.T) {
	meta := map[string]interface{}{}
	applyTierWorkMetadata(meta, nil, false, "")
	if _, exists := meta["commercial_use"]; exists {
		t.Fatal("nil snapshot must not write commercial_use for legacy tasks")
	}
	applyTierWorkMetadata(meta, &workerTierSnapshot{TierCode: "free", WatermarkRequired: true, CommercialUse: false}, true, "originals/t1.mp4")
	if meta["watermarked"] != true || meta["commercial_use"] != false || meta["original_object_key"] != "originals/t1.mp4" {
		t.Fatalf("unexpected meta: %#v", meta)
	}
}
