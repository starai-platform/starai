package handler

import (
	"reflect"
	"strings"
	"testing"
)

func TestConfigReadKeys(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
		bad  bool
	}{
		{"", nil, false},
		{"site_base_url, api_docs_enabled", []string{"site_base_url", "api_docs_enabled"}, false},
		{",", nil, true},
		{"site_base_url,", nil, true},
		{" ", nil, true},
		{strings.Repeat("a", 129), nil, true},
		{strings.Repeat("site_name,", 129), nil, true},
	} {
		got, err := configReadKeys(tc.raw)
		if (err != nil) != tc.bad || (!tc.bad && !reflect.DeepEqual(got, tc.want)) {
			t.Fatalf("parse %q: %v, %v", tc.raw, got, err)
		}
	}
}
