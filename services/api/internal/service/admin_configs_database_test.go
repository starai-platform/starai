package service

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFilteredAdminConfigsDatabase(t *testing.T) {
	dsn := os.Getenv("PERFORMANCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PERFORMANCE_TEST_DATABASE_URL for isolated config projection regression")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1 // Keep the temporary table scoped to one test connection.
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `CREATE TEMP TABLE system_configs(key text PRIMARY KEY,value jsonb)`); err != nil {
		t.Fatal(err)
	}
	dictionary, _ := json.Marshal([]map[string]string{{"locale": "en-US", "value": strings.Repeat("translation", 250000)}})
	if _, err := pool.Exec(ctx, `INSERT INTO system_configs VALUES
		('site_base_url','"https://front.example.org"'),
		('sync_api_key','"private-config-test-secret"'),
		('ui_translation_overrides',$1::jsonb)`, string(dictionary)); err != nil {
		t.Fatal(err)
	}
	svc := NewAdminService(pool, nil, "")
	selected, err := svc.GetFilteredSystemConfigs(ctx, []string{"site_base_url"}, nil)
	if err != nil || len(selected) != 1 || selected["site_base_url"] != "https://front.example.org" {
		t.Fatalf("selected config: %#v err=%v", selected, err)
	}
	body, _ := json.Marshal(selected)
	if len(body) > 100 {
		t.Fatalf("small settings read included the dictionary: %d bytes", len(body))
	}
	general, err := svc.GetFilteredSystemConfigs(ctx, nil, []string{"ui_translation_overrides"})
	if err != nil || len(general) != 2 {
		t.Fatalf("general config: len=%d err=%v", len(general), err)
	}
	secret := general["sync_api_key"]
	if secret == nil || secret == "private-config-test-secret" {
		t.Fatal("filtered admin config did not mask the secret")
	}
	full, err := svc.GetSystemConfigs(ctx)
	if err != nil || len(full) != 3 || full["ui_translation_overrides"] == nil || full["sync_api_key"] != secret {
		t.Fatalf("legacy full read changed: len=%d err=%v", len(full), err)
	}
	for _, keys := range [][]string{{"missing"}, {"site_base_url' OR true --"}, {"site_base_url"}} {
		exclude := []string(nil)
		if keys[0] == "site_base_url" {
			exclude = keys
		}
		got, err := svc.GetFilteredSystemConfigs(ctx, keys, exclude)
		if err != nil || len(got) != 0 {
			t.Fatalf("empty projection leaked config: len=%d err=%v", len(got), err)
		}
	}
}
