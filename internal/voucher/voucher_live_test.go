package voucher

import (
	"context"
	"os"
	"testing"

	"account-book-api/internal/config"
	"account-book-api/internal/store"
)

func TestLivePresign(t *testing.T) {
	settings := config.Load()
	if os.Getenv("MINIO_ENDPOINT") != "" {
		settings.MinioEndpoint = os.Getenv("MINIO_ENDPOINT")
	}
	dsn := settings.DatabaseURL
	ctx := context.Background()
	st, err := store.Connect(ctx, dsn)
	if err != nil {
		t.Skip(err)
	}
	defer st.Close()
	svc, err := New(settings, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBucket(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Upload(ctx, "live-user", "live-voucher", "image/jpeg", true, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.UploadURL == nil || *res.UploadURL == "" {
		t.Fatal("missing upload url")
	}
	if res.ObjectKey != "live-user/live-voucher" {
		t.Fatalf("key %s", res.ObjectKey)
	}
}
