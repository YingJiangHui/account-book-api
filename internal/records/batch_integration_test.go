package records

import (
	"context"
	"os"
	"testing"

	"account-book-api/internal/store"
	"account-book-api/internal/timex"
	"account-book-api/internal/ulid"
)

func TestBatchCreateAndConflict(t *testing.T) {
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

	userA := ulid.New()
	userB := ulid.New()
	now := timex.Now()
	for _, u := range []string{userA, userB} {
		_, err = st.Pool.Exec(ctx, `INSERT INTO users (id, logto_sub, email, created_at, updated_at) VALUES ($1,$2,$3,$4,$4)`,
			u, "batch-"+u, u+"@example.com", now)
		if err != nil {
			t.Fatal(err)
		}
	}

	svc := &Service{Store: st}
	id := ulid.New()
	results, err := svc.CreateMany(ctx, userA, []BatchItem{
		{ClientKey: "a", ID: id, Category: "-", Amount: "8.80", CreateAt: "2026-12-22T12:00:00", LedgerID: "main", Note: "咖啡"},
		{ClientKey: "b", ID: "", Category: "-", Amount: "1.00", CreateAt: "2026-12-22T12:00:00", LedgerID: "main"},
		{ClientKey: "c", ID: ulid.New(), Category: "-", Amount: "bad", CreateAt: "2026-12-22T12:00:00", LedgerID: "main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !results[0].OK || results[1].OK || results[2].OK {
		t.Fatalf("unexpected results %+v", results)
	}

	conflict, err := svc.CreateMany(ctx, userB, []BatchItem{
		{ClientKey: "x", ID: id, Category: "-", Amount: "8.80", CreateAt: "2026-12-22T12:00:00", LedgerID: "main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if conflict[0].OK || conflict[0].Error == nil || *conflict[0].Error != "id conflict" {
		t.Fatalf("want id conflict, got %+v", conflict[0])
	}
}
