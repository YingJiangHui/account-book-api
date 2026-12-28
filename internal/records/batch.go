package records

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"account-book-api/internal/store"
	"account-book-api/internal/timex"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type BatchItem struct {
	ClientKey        string   `json:"clientKey"`
	ID               string   `json:"id"`
	Category         string   `json:"category"`
	Base             string   `json:"base"`
	ExploreID        string   `json:"exploreId"`
	OverlayExploreID string   `json:"overlayExploreId"`
	IncomeTagID      string   `json:"incomeTagId"`
	Amount           string   `json:"amount"`
	Note             string   `json:"note"`
	CreateAt         string   `json:"createAt"`
	LedgerID         string   `json:"ledgerId"`
	VoucherIDs       []string `json:"voucherIds"`
}

type BatchResult struct {
	ClientKey string  `json:"clientKey"`
	OK        bool    `json:"ok"`
	ID        *string `json:"id"`
	Error     *string `json:"error"`
}

type Service struct {
	Store *store.Store
}

func (s *Service) CreateMany(ctx context.Context, userID string, items []BatchItem) ([]BatchResult, error) {
	now := timex.Now()
	tx, err := s.Store.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	results := make([]BatchResult, 0, len(items))
	for _, item := range items {
		results = append(results, s.createOne(ctx, tx, userID, item, now))
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return results, nil
}

func (s *Service) createOne(ctx context.Context, tx pgx.Tx, userID string, item BatchItem, nowTime any) BatchResult {
	_ = nowTime
	fail := func(msg string) BatchResult {
		return BatchResult{ClientKey: item.ClientKey, OK: false, Error: &msg}
	}
	amount, err := decimal.NewFromString(item.Amount)
	if err != nil {
		return fail("invalid amount")
	}
	if strings.TrimSpace(item.ID) == "" {
		return fail("id required")
	}
	if strings.TrimSpace(item.LedgerID) == "" {
		return fail("ledgerId required")
	}
	if strings.TrimSpace(item.CreateAt) == "" {
		return fail("createAt required")
	}
	if item.Category != "+" {
		item.Category = "-"
	}
	ts := timex.Now()
	clocks := map[string]string{}
	for _, k := range []string{"category", "base", "explore_id", "overlay_explore_id", "income_tag_id", "amount", "note", "create_at", "ledger_id", "voucher_ids"} {
		clocks[k] = timex.FormatISO(ts)
	}
	clockJSON, _ := json.Marshal(clocks)
	voucherJSON, _ := json.Marshal(item.VoucherIDs)
	if item.VoucherIDs == nil {
		voucherJSON = []byte("[]")
	}

	_, err = tx.Exec(ctx, "SAVEPOINT batch_item")
	if err != nil {
		return fail(err.Error())
	}

	var existingUser *string
	scanErr := tx.QueryRow(ctx, `SELECT user_id FROM records WHERE id=$1`, item.ID).Scan(&existingUser)
	if scanErr != nil && scanErr != pgx.ErrNoRows {
		_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT batch_item")
		return fail(scanErr.Error())
	}
	if scanErr == nil && existingUser != nil && *existingUser != userID {
		_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT batch_item")
		return fail("id conflict")
	}

	if scanErr == nil {
		_, err = tx.Exec(ctx, `UPDATE records SET deleted_at=NULL, category=$2, base=$3, explore_id=$4, overlay_explore_id=$5,
			income_tag_id=$6, amount=$7, note=$8, create_at=$9, ledger_id=$10, voucher_ids=$11::jsonb, updated_at=$12, field_clocks=$13::jsonb
			WHERE id=$1`, item.ID, item.Category, item.Base, item.ExploreID, item.OverlayExploreID, item.IncomeTagID, amount, item.Note, item.CreateAt, item.LedgerID, voucherJSON, ts, clockJSON)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO records (id, user_id, created_at, updated_at, deleted_at, category, base, explore_id, overlay_explore_id,
			income_tag_id, amount, note, create_at, ledger_id, voucher_ids, field_clocks)
			VALUES ($1,$2,$3,$3,NULL,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14::jsonb)`,
			item.ID, userID, ts, item.Category, item.Base, item.ExploreID, item.OverlayExploreID, item.IncomeTagID, amount, item.Note, item.CreateAt, item.LedgerID, voucherJSON, clockJSON)
	}
	if err != nil {
		_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT batch_item")
		return fail(err.Error())
	}
	_, _ = tx.Exec(ctx, "RELEASE SAVEPOINT batch_item")
	id := item.ID
	return BatchResult{ClientKey: item.ClientKey, OK: true, ID: &id}
}

func ParseItems(raw []any) []BatchItem {
	out := make([]BatchItem, 0, len(raw))
	for _, item := range raw {
		b, _ := json.Marshal(item)
		var parsed BatchItem
		_ = json.Unmarshal(b, &parsed)
		if m, ok := item.(map[string]any); ok {
			if parsed.ClientKey == "" {
				parsed.ClientKey = str(m, "clientKey", "client_key")
			}
			if parsed.ID == "" {
				parsed.ID = str(m, "id")
			}
			if parsed.Amount == "" {
				parsed.Amount = str(m, "amount")
			}
			if parsed.LedgerID == "" {
				parsed.LedgerID = str(m, "ledgerId", "ledger_id")
			}
			if parsed.CreateAt == "" {
				parsed.CreateAt = str(m, "createAt", "create_at")
			}
		}
		if parsed.Amount != "" {
			parsed.Amount = fmt.Sprint(parsed.Amount)
		}
		out = append(out, parsed)
	}
	return out
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return ""
}
