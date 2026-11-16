package main

import "testing"

func TestWorkPoster_videoURL_leftEmpty(t *testing.T) {
	video := "https://cdn.example.com/works/clip.mp4"
	if got := workPoster("", video); got != "" {
		t.Fatalf("empty poster = %q", got)
	}
	if got := workPoster(video, video); got != "" {
		t.Fatalf("same url poster = %q", got)
	}
	if got := workPoster("https://cdn.example.com/videos/task/content", video); got != "" {
		t.Fatalf("content url poster = %q", got)
	}
}

func TestNotificationWorkID_blank_hasNoTarget(t *testing.T) {
	if notificationWorkID(" ") != nil {
		t.Fatal("blank work id was stored")
	}
}

func TestNotificationWorkID_existingPublicID_kept(t *testing.T) {
	if got := notificationWorkID(" work_9 "); got != "work_9" {
		t.Fatalf("work id = %v", got)
	}
}

func TestWorkPoster_imageURL_kept(t *testing.T) {
	image := "https://cdn.example.com/works/frame.jpg"
	video := "https://cdn.example.com/works/clip.mp4"
	if got := workPoster(image, video); got != image {
		t.Fatalf("image poster = %q", got)
	}
}
