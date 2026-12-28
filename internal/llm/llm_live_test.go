package llm

import (
	"os"
	"testing"

	"account-book-api/internal/config"
)

func TestLiveTextExtract(t *testing.T) {
	if os.Getenv("DEEPSEEK_API_KEY") == "" && os.Getenv("RUN_LLM_LIVE") == "" {
		// Load from local .env via config.Load when present.
	}
	settings := config.Load()
	if settings.DeepseekAPIKey == "" {
		t.Skip("DEEPSEEK_API_KEY not set")
	}
	text := "午饭花了18.5元"
	now := "2026-12-22T12:30:00"
	svc := New(settings)
	res, err := svc.Extract(ExtractRequest{Mode: "text", Text: &text, Now: &now})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scene != "text" {
		t.Fatalf("scene %s", res.Scene)
	}
	if len(res.Items) == 0 {
		t.Fatal("expected items")
	}
}
