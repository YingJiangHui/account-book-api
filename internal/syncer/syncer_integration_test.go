package syncer

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"account-book-api/internal/store"
	"account-book-api/internal/timex"
	"account-book-api/internal/ulid"
)

func TestPushPullLWW(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://account:account@127.0.0.1:5434/account_book"
	}
	ctx := context.Background()
	st, err := store.Connect(ctx, dsn)
	if err != nil {
		t.Skip(err)
	}
	defer st.Close()
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}

	userID := ulid.New()
	_, err = st.Pool.Exec(ctx, `INSERT INTO users (id, logto_sub, email, created_at, updated_at) VALUES ($1,$2,$3,$4,$4)`,
		userID, "test-"+userID, userID+"@example.com", timex.Now())
	if err != nil {
		t.Fatal(err)
	}

	svc := &Service{Store: st}
	now := timex.FormatISO(timex.Now())
	ledgerID := ulid.New()
	recordID := ulid.New()
	body := map[string]any{
		"ledgers": []any{
			map[string]any{"id": ledgerID, "name": "测试账本", "themeKey": "gold", "archived": false, "updatedAt": now},
		},
		"records": []any{
			map[string]any{
				"id": recordID, "category": "-", "amount": "12.50", "note": "午饭",
				"createAt": now, "ledgerId": ledgerID, "updatedAt": now, "voucherIds": []any{},
			},
		},
	}
	res, err := svc.Push(ctx, userID, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Ledgers) != 1 || res.Ledgers[0].Status != "created" {
		t.Fatalf("ledger result %+v", res.Ledgers)
	}
	if len(res.Records) != 1 || res.Records[0].Status != "created" {
		t.Fatalf("record result %+v", res.Records)
	}

	pulled, err := svc.Pull(ctx, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	records, _ := pulled["records"].([]map[string]any)
	if len(records) != 1 {
		t.Fatalf("pull records %v", pulled["records"])
	}
	if records[0]["amount"] != "12.50" {
		t.Fatalf("amount %v", records[0]["amount"])
	}

	older := timex.FormatISO(timex.Now().Add(-time.Hour))
	skipBody := map[string]any{
		"records": []any{
			map[string]any{
				"id": recordID, "note": "旧备注", "updatedAt": older, "amount": "12.50",
				"category": "-", "createAt": now, "ledgerId": ledgerID,
			},
		},
	}
	skipped, err := svc.Push(ctx, userID, skipBody)
	if err != nil {
		t.Fatal(err)
	}
	if skipped.Records[0].Status != "skipped" && skipped.Records[0].Status != "updated" {
		t.Fatalf("unexpected status %s", skipped.Records[0].Status)
	}

	_, err = svc.Push(ctx, userID, map[string]any{
		"records": []any{
			map[string]any{"id": ulid.New(), "amount": json.Number("1.23"), "updatedAt": now, "category": "-", "createAt": now, "ledgerId": ledgerID},
		},
	})
	if err == nil {
		t.Fatal("float amount should fail")
	}
}
