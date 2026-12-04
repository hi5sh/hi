package cli

import (
	"encoding/json"
	"os"
	"testing"
)

// appTestReviewState writes hi agent review's record of a review, as
// the review's own process would.
func appTestReviewState(t *testing.T, rv review, report string) {
	t.Helper()
	os.MkdirAll(reviewStateFile(rv.ID), 0o700)
	if err := saveReview(&rv); err != nil {
		t.Fatal(err)
	}
	if report != "" {
		os.WriteFile(reviewStateFile(rv.ID, "report.md"), []byte(report), 0o600)
		data, _ := json.Marshal(rv)
		os.WriteFile(reviewStateFile(rv.ID, "report.json"), data, 0o600)
	}
}
