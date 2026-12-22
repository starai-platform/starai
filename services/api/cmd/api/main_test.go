package main

import (
	"slices"
	"testing"
)

func TestLocalCORSOrigins(t *testing.T) {
	defaults := []string{"http://localhost:3000", "http://localhost:3001", "http://127.0.0.1:3000", "http://127.0.0.1:3001"}
	for _, tc := range []struct {
		name, env, web, admin string
		extra                 []string
	}{
		{"unset", "development", "", "", nil},
		{"open", "development", "3100", "3101", []string{"http://localhost:3100", "http://127.0.0.1:3100", "http://localhost:3101", "http://127.0.0.1:3101"}},
		{"production", " Production ", "3100", "3101", nil},
		{"duplicates", "development", "3000", "3001", nil},
		{"same port", "development", " 3100 ", "3100", []string{"http://localhost:3100", "http://127.0.0.1:3100"}},
		{"boundaries", "development", "1", "65535", []string{"http://localhost:1", "http://127.0.0.1:1", "http://localhost:65535", "http://127.0.0.1:65535"}},
		{"default http", "development", "80", "", []string{"http://localhost", "http://127.0.0.1"}},
		{"out of range", "development", "0", "65536", nil},
		{"malformed", "development", "-1", "3100/path", nil},
		{"malformed web", "development", "3100@other.invalid", "3101", []string{"http://localhost:3101", "http://127.0.0.1:3101"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WEB_PORT", tc.web)
			t.Setenv("ADMIN_PORT", tc.admin)
			want := slices.Concat(defaults, tc.extra)
			if got := localCORSOrigins(tc.env); !slices.Equal(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
