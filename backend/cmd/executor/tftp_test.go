package main

import "testing"

// Audit 0.4 (N9): 0.3's TFTP_PUBLICADO=si still counts; the English name wins.
func TestTFTPPublishedAcceptsTheOldName(t *testing.T) {
	for env, want := range map[[2]string]bool{{"yes", ""}: true, {"", "si"}: true, {"no", "si"}: false, {"", ""}: false, {"", "yes"}: false} {
		got := tftpPublished(func(k string) string {
			return map[string]string{"TFTP_PUBLISHED": env[0], "TFTP_PUBLICADO": env[1]}[k]
		})
		if got != want {
			t.Errorf("%v: %v", env, got)
		}
	}
}
