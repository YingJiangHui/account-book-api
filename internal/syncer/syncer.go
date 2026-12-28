package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"account-book-api/internal/httpx"
	"account-book-api/internal/store"
	"account-book-api/internal/timex"
	"account-book-api/internal/ulid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

type EntityIn struct {
	Raw map[string]any
}

type ResultItem struct {
	ID        string  `json:"id"`
	Status    string  `json:"status"`
	UpdatedAt *string `json:"updatedAt"`
}

type PushResponse struct {
	Ledgers     []ResultItem `json:"ledgers"`
	Records     []ResultItem `json:"records"`
	MainTags    []ResultItem `json:"mainTags"`
	ExploreTags []ResultItem `json:"exploreTags"`
	IncomeTags  []ResultItem `json:"incomeTags"`
	Vouchers    []ResultItem `json:"vouchers"`
	ServerTime  string       `json:"serverTime"`
}

type Service struct {
	Store *store.Store
}

var collections = []struct {
	JSONKey string
	Table   string
	Fields  []string
}{
	{"ledgers", "ledgers", []string{"name", "theme_key", "archived"}},
	{"records", "records", []string{"category", "base", "explore_id", "overlay_explore_id", "income_tag_id", "amount", "note", "create_at", "ledger_id", "voucher_ids"}},
	{"mainTags", "main_tags", []string{"name"}},
	{"exploreTags", "explore_tags", []string{"text", "parent"}},
	{"incomeTags", "income_tags", []string{"text"}},
	{"vouchers", "vouchers", []string{"object_key", "content_type"}},
}

func (s *Service) Push(ctx context.Context, userID string, body map[string]any) (*PushResponse, error) {
	now := timex.Now()
	out := &PushResponse{ServerTime: timex.FormatISO(now)}
	tx, err := s.Store.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	for _, col := range collections {
		items := asEntityList(body[col.JSONKey], body[httpx.ToSnake(col.JSONKey)])
		results := make([]ResultItem, 0, len(items))
		for _, item := range items {
			res, err := s.upsert(ctx, tx, userID, col.Table, col.Fields, item, now)
			if err != nil {
				return nil, err
			}
			results = append(results, res)
		}
		switch col.JSONKey {
		case "ledgers":
			out.Ledgers = results
		case "records":
			out.Records = results
		case "mainTags":
			out.MainTags = results
		case "exploreTags":
			out.ExploreTags = results
		case "incomeTags":
			out.IncomeTags = results
		case "vouchers":
			out.Vouchers = results
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) Pull(ctx context.Context, userID string, since *time.Time) (map[string]any, error) {
	now := timex.Now()
	out := map[string]any{
		"since":      nil,
		"serverTime": timex.FormatISO(now),
	}
	if since != nil {
		out["since"] = timex.FormatISO(since.UTC())
	}
	for _, col := range collections {
		rows, err := s.listChanged(ctx, col.Table, col.Fields, userID, since)
		if err != nil {
			return nil, err
		}
		out[col.JSONKey] = rows
	}
	return out, nil
}

func (s *Service) CachedPush(ctx context.Context, userID, key string) (json.RawMessage, error) {
	var raw string
	err := s.Store.Pool.QueryRow(ctx, `SELECT response_json FROM idempotency_keys WHERE user_id=$1 AND key=$2`, userID, key).Scan(&raw)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func (s *Service) SaveIdempotency(ctx context.Context, userID, key string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.Store.Pool.Exec(ctx, `INSERT INTO idempotency_keys (id, user_id, key, response_json, created_at) VALUES ($1,$2,$3,$4,$5)`,
		ulid.New(), userID, key, string(b), timex.Now())
	return err
}

func asEntityList(values ...any) []map[string]any {
	for _, v := range values {
		arr, ok := v.([]any)
		if !ok {
			continue
		}
		out := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func fieldValue(entity map[string]any, snake string) (any, bool) {
	if v, ok := entity[snake]; ok {
		return v, true
	}
	camel := httpx.ToCamel(snake)
	if v, ok := entity[camel]; ok {
		return v, true
	}
	return nil, false
}

func parseTimeAny(v any) *time.Time {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case string:
		parsed, err := timex.ParseISO(t)
		if err != nil {
			return nil
		}
		return &parsed
	default:
		return nil
	}
}

func clockMap(raw any) map[string]time.Time {
	out := map[string]time.Time{}
	m, ok := raw.(map[string]any)
	if !ok {
		return out
	}
	for k, v := range m {
		if v == nil {
			continue
		}
		if ts := parseTimeAny(v); ts != nil {
			out[k] = *ts
			out[httpx.ToSnake(k)] = *ts
		}
	}
	return out
}

func (s *Service) upsert(ctx context.Context, tx pgx.Tx, userID, table string, fields []string, entity map[string]any, now time.Time) (ResultItem, error) {
	id, _ := entity["id"].(string)
	if strings.TrimSpace(id) == "" {
		return ResultItem{}, fmt.Errorf("id required")
	}
	updatedRaw, _ := fieldValue(entity, "updated_at")
	clientUpdated := parseTimeAny(updatedRaw)
	if clientUpdated == nil {
		t := now
		clientUpdated = &t
	}
	deletedRaw, hasDeleted := fieldValue(entity, "deleted_at")
	var clientDeleted *time.Time
	if hasDeleted {
		clientDeleted = parseTimeAny(deletedRaw)
	}
	clocksRaw, _ := fieldValue(entity, "field_clocks")
	clientClocks := clockMap(clocksRaw)

	existing, err := loadRow(ctx, tx, table, fields, id)
	if err != nil {
		return ResultItem{}, err
	}
	if existing != nil && existing.UserID != userID {
		existing = nil
	}

	if existing == nil {
		row := emptyRow(table, fields, id, userID, now, *clientUpdated)
		if hasDeleted {
			row.DeletedAt = clientDeleted
		}
		if err := applyFields(row, fields, entity, clientClocks, true, nil, clientUpdated, nil); err != nil {
			return ResultItem{}, err
		}
		if len(row.Clocks) == 0 {
			for _, f := range fields {
				row.Clocks[f] = timex.FormatISO(*clientUpdated)
			}
		}
		ensureDefaults(table, row)
		if err := insertRow(ctx, tx, table, fields, row); err != nil {
			return ResultItem{}, err
		}
		status := "created"
		if row.DeletedAt != nil {
			status = "deleted"
		}
		iso := timex.FormatISO(row.UpdatedAt)
		return ResultItem{ID: id, Status: status, UpdatedAt: &iso}, nil
	}

	changed := false
	if hasDeleted && deletedRaw != nil {
		if clientDeleted != nil && (existing.DeletedAt == nil || !clientDeleted.Before(*existing.DeletedAt)) {
			if existing.DeletedAt == nil || !existing.DeletedAt.Equal(*clientDeleted) {
				existing.DeletedAt = clientDeleted
				changed = true
			}
		}
	} else if (!hasDeleted || deletedRaw == nil) && existing.DeletedAt != nil {
		if !clientUpdated.Before(existing.UpdatedAt) {
			existing.DeletedAt = nil
			changed = true
		}
	}

	applied, err := applyFieldsChanged(existing, fields, entity, clientClocks, clientUpdated, existing.UpdatedAt)
	if err != nil {
		return ResultItem{}, err
	}
	if applied {
		changed = true
	}
	if changed {
		if clientUpdated.After(existing.UpdatedAt) {
			existing.UpdatedAt = *clientUpdated
		}
		if err := updateRow(ctx, tx, table, fields, existing); err != nil {
			return ResultItem{}, err
		}
		status := "updated"
		if existing.DeletedAt != nil {
			status = "deleted"
		}
		iso := timex.FormatISO(existing.UpdatedAt)
		return ResultItem{ID: id, Status: status, UpdatedAt: &iso}, nil
	}
	iso := timex.FormatISO(existing.UpdatedAt)
	return ResultItem{ID: id, Status: "skipped", UpdatedAt: &iso}, nil
}

type rowData struct {
	ID        string
	UserID    string
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
	Values    map[string]any
	Clocks    map[string]string
}

func emptyRow(table string, fields []string, id, userID string, now, updated time.Time) *rowData {
	_ = table
	vals := map[string]any{}
	for _, f := range fields {
		vals[f] = nil
	}
	return &rowData{ID: id, UserID: userID, CreatedAt: now, UpdatedAt: updated, Values: vals, Clocks: map[string]string{}}
}

func applyFields(row *rowData, fields []string, entity map[string]any, clientClocks map[string]time.Time, create bool, serverClocks map[string]time.Time, fallback, serverUpdated *time.Time) error {
	_, err := applyFieldsChanged(row, fields, entity, clientClocks, fallback, derefTime(serverUpdated))
	_ = create
	_ = serverClocks
	return err
}

func derefTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func applyFieldsChanged(row *rowData, fields []string, entity map[string]any, clientClocks map[string]time.Time, fallback *time.Time, serverUpdated time.Time) (bool, error) {
	changed := false
	serverClocks := map[string]time.Time{}
	for k, v := range row.Clocks {
		if ts, err := timex.ParseISO(v); err == nil {
			serverClocks[k] = ts
		}
	}
	for _, field := range fields {
		value, present := fieldValue(entity, field)
		if !present {
			continue
		}
		if value == nil && field != "archived" {
			continue
		}
		if field == "amount" && value != nil {
			dec, err := parseAmount(value)
			if err != nil {
				return false, err
			}
			value = dec
		}
		if field == "voucher_ids" && value == nil {
			value = []any{}
		}
		var clientTS *time.Time
		if ts, ok := clientClocks[field]; ok {
			clientTS = &ts
		} else {
			clientTS = fallback
		}
		var serverTS *time.Time
		if ts, ok := serverClocks[field]; ok {
			serverTS = &ts
		} else if !serverUpdated.IsZero() {
			t := serverUpdated
			serverTS = &t
		}
		if row.CreatedAt.Equal(row.UpdatedAt) && len(row.Clocks) == 0 && serverUpdated.IsZero() {
			// create path handled by caller clocks fill
		}
		creating := row.Values[field] == nil && len(serverClocks) == 0 && row.CreatedAt.Equal(row.UpdatedAt) == false
		_ = creating

		if serverUpdated.IsZero() {
			row.Values[field] = value
			if clientTS != nil {
				row.Clocks[field] = timex.FormatISO(*clientTS)
			}
			changed = true
			continue
		}

		if clientTS == nil {
			continue
		}
		if serverTS != nil && clientTS.Before(*serverTS) {
			continue
		}
		if !equalValue(row.Values[field], value) {
			row.Values[field] = value
			changed = true
		}
		row.Clocks[field] = timex.FormatISO(*clientTS)
		changed = true
	}
	return changed, nil
}

func existingIsNew(row *rowData) bool {
	return row.UserID != "" && len(row.Clocks) == 0
}

func parseAmount(v any) (decimal.Decimal, error) {
	switch n := v.(type) {
	case string:
		return decimal.NewFromString(n)
	case json.Number:
		if strings.Contains(n.String(), ".") {
			return decimal.Zero, fmt.Errorf("amount must not be float")
		}
		return decimal.NewFromString(n.String())
	case float64:
		return decimal.Zero, fmt.Errorf("amount must not be float")
	case int:
		return decimal.NewFromInt(int64(n)), nil
	case int64:
		return decimal.NewFromInt(n), nil
	default:
		return decimal.Zero, fmt.Errorf("amount must be string or Decimal, not float")
	}
}

func equalValue(a, b any) bool {
	ab, _ := json.Marshal(normalizeJSON(a))
	bb, _ := json.Marshal(normalizeJSON(b))
	return string(ab) == string(bb)
}

func normalizeJSON(v any) any {
	switch t := v.(type) {
	case decimal.Decimal:
		return t.StringFixed(2)
	default:
		return v
	}
}

func ensureDefaults(table string, row *rowData) {
	set := func(k string, v any) {
		if row.Values[k] == nil {
			row.Values[k] = v
		}
	}
	switch table {
	case "records":
		set("category", "-")
		set("amount", decimal.Zero)
		set("create_at", timex.FormatISO(timex.Now()))
		set("ledger_id", "main")
		set("base", "")
		set("explore_id", "")
		set("overlay_explore_id", "")
		set("income_tag_id", "")
		set("note", "")
		set("voucher_ids", []any{})
	case "ledgers":
		set("name", "账簿")
		set("theme_key", "gold")
		set("archived", false)
	case "main_tags":
		set("name", "")
	case "explore_tags":
		set("text", "")
		set("parent", "其他")
	case "income_tags":
		set("text", "")
	case "vouchers":
		set("object_key", "")
		set("content_type", "image/jpeg")
	}
}

func loadRow(ctx context.Context, tx pgx.Tx, table string, fields []string, id string) (*rowData, error) {
	cols := []string{"id", "user_id", "created_at", "updated_at", "deleted_at"}
	cols = append(cols, fields...)
	cols = append(cols, "field_clocks")
	q := fmt.Sprintf("SELECT %s FROM %s WHERE id=$1", strings.Join(cols, ","), table)
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	err := tx.QueryRow(ctx, q, id).Scan(ptrs...)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row := &rowData{
		ID:     fmt.Sprint(vals[0]),
		UserID: fmt.Sprint(vals[1]),
		Values: map[string]any{},
		Clocks: map[string]string{},
	}
	if t, ok := vals[2].(time.Time); ok {
		row.CreatedAt = t.UTC()
	}
	if t, ok := vals[3].(time.Time); ok {
		row.UpdatedAt = t.UTC()
	}
	if vals[4] != nil {
		if t, ok := vals[4].(time.Time); ok {
			tt := t.UTC()
			row.DeletedAt = &tt
		}
	}
	for i, f := range fields {
		row.Values[f] = decodeSQL(vals[5+i])
	}
	row.Clocks = decodeClocks(vals[len(vals)-1])
	return row, nil
}

func decodeSQL(v any) any {
	switch t := v.(type) {
	case []byte:
		var decoded any
		if json.Unmarshal(t, &decoded) == nil {
			return decoded
		}
		return string(t)
	case pgtype.Numeric:
		if !t.Valid {
			return nil
		}
		b, err := t.MarshalJSON()
		if err == nil {
			s := strings.Trim(string(b), `"`)
			if d, err := decimal.NewFromString(s); err == nil {
				return d
			}
			return s
		}
		return t
	default:
		return t
	}
}

func decodeClocks(v any) map[string]string {
	out := map[string]string{}
	switch t := v.(type) {
	case []byte:
		_ = json.Unmarshal(t, &out)
	case string:
		_ = json.Unmarshal([]byte(t), &out)
	case map[string]any:
		for k, val := range t {
			out[k] = fmt.Sprint(val)
		}
	}
	return out
}

func insertRow(ctx context.Context, tx pgx.Tx, table string, fields []string, row *rowData) error {
	cols := []string{"id", "user_id", "created_at", "updated_at", "deleted_at"}
	cols = append(cols, fields...)
	cols = append(cols, "field_clocks")
	args := []any{row.ID, row.UserID, row.CreatedAt, row.UpdatedAt, row.DeletedAt}
	for _, f := range fields {
		args = append(args, encodeSQL(f, row.Values[f]))
	}
	clocks, _ := json.Marshal(row.Clocks)
	args = append(args, clocks)
	ph := make([]string, len(args))
	for i := range args {
		ph[i] = fmt.Sprintf("$%d", i+1)
	}
	q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", table, strings.Join(cols, ","), strings.Join(ph, ","))
	_, err := tx.Exec(ctx, q, args...)
	return err
}

func updateRow(ctx context.Context, tx pgx.Tx, table string, fields []string, row *rowData) error {
	sets := []string{"updated_at=$1", "deleted_at=$2"}
	args := []any{row.UpdatedAt, row.DeletedAt}
	idx := 3
	for _, f := range fields {
		sets = append(sets, fmt.Sprintf("%s=$%d", f, idx))
		args = append(args, encodeSQL(f, row.Values[f]))
		idx++
	}
	sets = append(sets, fmt.Sprintf("field_clocks=$%d", idx))
	clocks, _ := json.Marshal(row.Clocks)
	args = append(args, clocks)
	idx++
	args = append(args, row.ID)
	q := fmt.Sprintf("UPDATE %s SET %s WHERE id=$%d", table, strings.Join(sets, ","), idx)
	_, err := tx.Exec(ctx, q, args...)
	return err
}

func encodeSQL(field string, v any) any {
	if field == "voucher_ids" || field == "archived" {
		if field == "voucher_ids" {
			b, _ := json.Marshal(v)
			return b
		}
	}
	if field == "amount" {
		if d, ok := v.(decimal.Decimal); ok {
			return d
		}
	}
	return v
}

func (s *Service) listChanged(ctx context.Context, table string, fields []string, userID string, since *time.Time) ([]map[string]any, error) {
	cols := []string{"id", "updated_at", "deleted_at", "field_clocks"}
	cols = append(cols, fields...)
	q := fmt.Sprintf("SELECT %s FROM %s WHERE user_id=$1", strings.Join(cols, ","), table)
	args := []any{userID}
	if since != nil {
		q += " AND (updated_at > $2 OR (deleted_at IS NOT NULL AND deleted_at > $2))"
		args = append(args, *since)
	}
	rows, err := s.Store.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		item := map[string]any{
			"id":        fmt.Sprint(vals[0]),
			"deletedAt": nil,
		}
		if t, ok := vals[1].(time.Time); ok {
			item["updatedAt"] = timex.FormatISO(t)
		}
		if vals[2] != nil {
			if t, ok := vals[2].(time.Time); ok {
				item["deletedAt"] = timex.FormatISO(t)
			}
		}
		clocks := decodeClocks(vals[3])
		camelClocks := map[string]string{}
		for k, v := range clocks {
			if ts, err := timex.ParseISO(v); err == nil {
				camelClocks[httpx.ToCamel(k)] = timex.FormatISO(ts)
			} else {
				camelClocks[httpx.ToCamel(k)] = v
			}
		}
		item["fieldClocks"] = camelClocks
		for i, f := range fields {
			item[httpx.ToCamel(f)] = serializeAPI(f, decodeSQL(vals[4+i]))
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func serializeAPI(field string, v any) any {
	if field == "amount" {
		switch n := v.(type) {
		case decimal.Decimal:
			return n.StringFixed(2)
		case string:
			d, err := decimal.NewFromString(n)
			if err == nil {
				return d.StringFixed(2)
			}
		default:
			d, err := decimal.NewFromString(fmt.Sprint(v))
			if err == nil {
				return d.StringFixed(2)
			}
			if decoded := decodeSQL(v); decoded != v {
				return serializeAPI(field, decoded)
			}
		}
	}
	return v
}
