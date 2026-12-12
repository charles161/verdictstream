package stream

import (
	"strings"
	"testing"
)

func TestFirstSentenceSkipsInitialsAndAbbreviations(t *testing.T) {
	body := "From: Senior Underwriter D. Patel (Meridian) to Apex Broker: Confirmed that Manuscript Endorsement #12 supersedes standard Form Endorsement 7 and raises the sub-limit to $7,500,000. All other terms stay."
	got := firstSentence(body)
	if !strings.Contains(got, "Patel") || !strings.Contains(got, "$7,500,000.") {
		t.Fatalf("firstSentence truncated prematurely on initial: %q", got)
	}
	if strings.Contains(got, "All other terms") {
		t.Fatalf("firstSentence failed to stop at real sentence end: %q", got)
	}
}
