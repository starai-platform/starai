package main

import "strings"

func workPoster(candidate, mediaURL string) string {
	candidate = strings.TrimSpace(candidate)
	mediaURL = strings.TrimSpace(mediaURL)
	if candidate == "" || strings.EqualFold(candidate, mediaURL) || videoLikeURL(candidate) {
		return ""
	}
	return candidate
}

func videoLikeURL(raw string) bool {
	path := strings.ToLower(strings.SplitN(raw, "?", 2)[0])
	path = strings.SplitN(path, "#", 2)[0]
	for _, ext := range []string{".mp4", ".webm", ".mov", ".m4v", ".avi", ".mkv"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return strings.Contains(path, "/videos/") && strings.HasSuffix(path, "/content")
}
