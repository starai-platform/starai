package service

import "testing"

func TestFilterPresetModelCodesDropsMissingAndDuplicates(t *testing.T) {
	allowed := map[string]struct{}{
		"gpt-6-astra": {},
		"gpt-6-sol":   {},
	}
	got := filterPresetModelCodes([]string{" chat_demo_v1 ", "gpt-6-astra", "gpt-6-astra", "gpt-6-sol", ""}, allowed)
	if len(got) != 2 || got[0] != "gpt-6-astra" || got[1] != "gpt-6-sol" {
		t.Fatalf("filtered codes = %#v", got)
	}
}
