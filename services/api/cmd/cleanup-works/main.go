// cleanup-works previews the current retention policy by default.
// Destructive execution requires an explicit -apply argument.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/starai/api/internal/config"
	"github.com/starai/api/internal/db"
	"github.com/starai/api/internal/service"
	"github.com/starai/api/internal/storage"
)

func main() {
	apply := flag.Bool("apply", false, "delete expired generated works and their unshared files")
	batchSize := flag.Int("batch-size", 200, "works per batch, 1 to 500")
	maxBatches := flag.Int("max-batches", 10, "maximum batches to process")
	timeout := flag.Duration("timeout", 10*time.Minute, "maximum run duration")
	flag.Parse()
	if flag.NArg() != 0 || *batchSize < 1 || *batchSize > 500 || *maxBatches < 1 || *maxBatches > 1000 || *timeout <= 0 {
		log.Fatal("invalid arguments, use -help for usage")
	}
	_ = godotenv.Load("../../.env.local", "../../.env", ".env.local", ".env")
	cfg := config.Load()
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database connection: %v", err)
	}
	defer pool.Close()
	storageCfg := storage.LoadConfig(ctx, pool, storage.Config{
		Provider: "minio", Endpoint: cfg.MinioEndpoint, AccessKey: cfg.MinioAccessKey,
		SecretKey: cfg.MinioSecretKey, Bucket: cfg.MinioBucket,
		PublicURL: cfg.MinioPublicURL, UseSSL: cfg.MinioUseSSL,
	})
	var store storage.Store
	if storageCfg.Provider == "local" {
		publicURL := strings.TrimRight(strings.TrimSpace(cfg.LocalStoragePublicURL), "/")
		if publicURL == "" {
			publicURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/") + "/uploads-local"
		}
		if !strings.HasPrefix(publicURL, "http://") && !strings.HasPrefix(publicURL, "https://") {
			log.Fatal("local storage needs LOCAL_STORAGE_PUBLIC_URL or BASE_URL matching the original media URLs")
		}
		store, err = storage.NewLocal("", publicURL)
	} else {
		// Preview and deletion never create buckets or alter bucket policy.
		store, err = storage.NewForCleanup(storageCfg)
	}
	if err != nil {
		log.Fatalf("storage configuration: %v", err)
	}
	works := service.NewWorksService(pool)
	preview, err := works.PreviewExpired(ctx, store, 20)
	if err != nil {
		log.Fatalf("cleanup preview: %v", err)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(preview); err != nil {
		log.Fatal(err)
	}
	if !*apply {
		fmt.Println("Preview only. No records or files were deleted. Use -apply after reviewing the current policy and sample.")
		return
	}
	total := 0
	for batch := 0; batch < *maxBatches; batch++ {
		count, err := works.CleanupExpired(ctx, store, *batchSize)
		total += count
		if err != nil {
			log.Fatalf("removed %d works; failed records retained for retry: %v", total, err)
		}
		if count < *batchSize {
			break
		}
	}
	fmt.Printf("Removed %d expired generated works. Shared files, uploads and gallery works were preserved.\n", total)
}
