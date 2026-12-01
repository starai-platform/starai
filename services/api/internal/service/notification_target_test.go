package service

import "testing"

func TestNotificationWorkID_blank_hasNoTarget(t *testing.T) {
	if notificationWorkID("  ") != "" {
		t.Fatal("blank work id should not become a target")
	}
}

func TestNotificationWorkID_existingPublicID_kept(t *testing.T) {
	if got := notificationWorkID(" work_12 "); got != "work_12" {
		t.Fatalf("work id = %q", got)
	}
}