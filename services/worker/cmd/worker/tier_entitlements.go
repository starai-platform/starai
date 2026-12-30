package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type workerTierSnapshot struct {
	TierCode          string `json:"tier_code"`
	TierSource        string `json:"tier_source"`
	WatermarkRequired bool   `json:"watermark_required"`
	CommercialUse     bool   `json:"commercial_use"`
}

type workerWatermarkConfig struct {
	ObjectKey string  `json:"object_key"`
	LogoPath  string  `json:"logo_path"`
	MarginPx  int     `json:"margin_px"`
	Opacity   float64 `json:"opacity"`
}

func defaultWorkerQueueWeights() map[string]int {
	return map[string]int{
		"image_priority":    6,
		"image":             3,
		"workflow_priority": 6,
		"workflow":          3,
		"default":           1,
	}
}

func parseWorkerQueueWeights(raw []byte) map[string]int {
	weights := defaultWorkerQueueWeights()
	if len(raw) == 0 {
		return weights
	}
	var parsed map[string]int
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return weights
	}
	for k, v := range parsed {
		if v > 0 {
			weights[k] = v
		}
	}
	return weights
}

func loadWorkerQueueWeights(ctx context.Context, pool *pgxpool.Pool) map[string]int {
	if pool == nil {
		return defaultWorkerQueueWeights()
	}
	var raw []byte
	err := pool.QueryRow(ctx, `SELECT value FROM system_configs WHERE key='tier_queue_weights'`).Scan(&raw)
	if err != nil {
		return defaultWorkerQueueWeights()
	}
	return parseWorkerQueueWeights(raw)
}

func loadTaskTierSnapshot(ctx context.Context, pool *pgxpool.Pool, taskNo string) (*workerTierSnapshot, error) {
	if pool == nil || strings.TrimSpace(taskNo) == "" {
		return nil, nil
	}
	var raw []byte
	err := pool.QueryRow(ctx, `SELECT tier_snapshot FROM tasks WHERE task_no=$1`, taskNo).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) || len(raw) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snap workerTierSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	if snap.TierSource == "disabled" {
		return nil, nil
	}
	return &snap, nil
}

func loadWorkerWatermarkConfig(ctx context.Context, pool *pgxpool.Pool) workerWatermarkConfig {
	cfg := workerWatermarkConfig{MarginPx: 24, Opacity: 0.55}
	if pool == nil {
		return cfg
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT value FROM system_configs WHERE key='tier_watermark_asset'`).Scan(&raw); err != nil || len(raw) == 0 {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	if cfg.MarginPx <= 0 {
		cfg.MarginPx = 24
	}
	if cfg.Opacity <= 0 || cfg.Opacity > 1 {
		cfg.Opacity = 0.55
	}
	return cfg
}

// buildVideoWatermarkArgs builds ffmpeg arguments for a bottom-right semi-transparent
// StarAI watermark. If logoPath is non-empty, it overlays the logo image; otherwise it
// draws a clean semi-transparent "StarAI" badge.
func buildVideoWatermarkArgs(inputPath, outputPath string, cfg workerWatermarkConfig) []string {
	margin := cfg.MarginPx
	if margin <= 0 {
		margin = 24
	}
	opacity := cfg.Opacity
	if opacity <= 0 || opacity > 1 {
		opacity = 0.55
	}
	if strings.TrimSpace(cfg.LogoPath) != "" {
		filter := fmt.Sprintf("[1:v]format=rgba,colorchannelmixer=aa=%.2f[wm];[0:v][wm]overlay=W-w-%d:H-h-%d", opacity, margin, margin)
		return []string{"-y", "-i", inputPath, "-i", cfg.LogoPath, "-filter_complex", filter, "-c:a", "copy", "-movflags", "+faststart", outputPath}
	}
	filter := fmt.Sprintf("drawtext=text='StarAI':fontcolor=white@%.2f:fontsize=28:x=w-tw-%d:y=h-th-%d:shadowcolor=black@0.35:shadowx=1:shadowy=1", opacity, margin, margin)
	return []string{"-y", "-i", inputPath, "-vf", filter, "-c:a", "copy", "-movflags", "+faststart", outputPath}
}

func applyVideoWatermarkFFmpeg(ctx context.Context, inputPath, outputPath string, cfg workerWatermarkConfig) error {
	ffmpegPath, err := ffmpegBinaryPath()
	if err != nil {
		return err
	}
	args := buildVideoWatermarkArgs(inputPath, outputPath, cfg)
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("视频水印叠加失败: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func applyTierWorkMetadata(meta map[string]interface{}, snap *workerTierSnapshot, watermarked bool, originalObjectKey string) {
	if meta == nil || snap == nil {
		return
	}
	meta["watermarked"] = watermarked
	meta["commercial_use"] = snap.CommercialUse
	if strings.TrimSpace(originalObjectKey) != "" {
		meta["original_object_key"] = originalObjectKey
	}
}
