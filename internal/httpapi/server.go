package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"account-book-api/internal/auth"
	"account-book-api/internal/config"
	"account-book-api/internal/httpx"
	"account-book-api/internal/llm"
	"account-book-api/internal/records"
	"account-book-api/internal/store"
	"account-book-api/internal/syncer"
	"account-book-api/internal/timex"
	"account-book-api/internal/user"
	"account-book-api/internal/voucher"
)

type Server struct {
	Settings config.Settings
	Store    *store.Store
	Auth     *auth.Verifier
	Users    *user.Service
	Sync     *syncer.Service
	Voucher  *voucher.Service
	LLM      *llm.Service
	Records  *records.Service
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /api/me", s.withAuth(s.me))
	mux.HandleFunc("POST /api/sync/push", s.withAuth(s.push))
	mux.HandleFunc("GET /api/sync/pull", s.withAuth(s.pull))
	mux.HandleFunc("POST /api/vouchers/upload", s.withAuth(s.uploadVoucher))
	mux.HandleFunc("POST /api/llm/extract", s.withAuth(s.extract))
	mux.HandleFunc("POST /api/records/batch", s.withAuth(s.batch))
	mux.HandleFunc("POST /api/webhooks/logto", s.webhook)
	return httpx.CORS(s.Settings.CORSOrigins, mux)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type authedFunc func(http.ResponseWriter, *http.Request, *store.User)

func (s *Server) withAuth(next authedFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := httpx.BearerToken(r)
		if token == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpx.WriteDetail(w, http.StatusUnauthorized, "Missing bearer token")
			return
		}
		claims, err := s.Auth.Verify(r.Context(), token)
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpx.WriteError(w, err)
			return
		}
		u, err := s.Users.ResolveOrCreate(r.Context(), claims)
		if err != nil {
			httpx.WriteDetail(w, http.StatusUnauthorized, err.Error())
			return
		}
		next(w, r, u)
	}
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, u *store.User) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id":        u.ID,
		"email":     u.Email,
		"logtoSub":  u.LogtoSub,
		"createdAt": timex.FormatISO(u.CreatedAt),
		"updatedAt": timex.FormatISO(u.UpdatedAt),
	})
}

func decodeJSON(r *http.Request, dest any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 20<<20))
	dec.UseNumber()
	return dec.Decode(dest)
}

func (s *Server) push(w http.ResponseWriter, r *http.Request, u *store.User) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key != "" {
		cached, err := s.Sync.CachedPush(r.Context(), u.ID, key)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		if cached != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(cached)
			return
		}
	}
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		httpx.WriteDetail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	result, err := s.Sync.Push(r.Context(), u.ID, body)
	if err != nil {
		if strings.Contains(err.Error(), "amount") {
			httpx.WriteDetail(w, http.StatusBadRequest, err.Error())
			return
		}
		httpx.WriteError(w, err)
		return
	}
	if key != "" {
		if err := s.Sync.SaveIdempotency(r.Context(), u.ID, key, result); err != nil {
			httpx.WriteError(w, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request, u *store.User) {
	var since *time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		parsed, err := timex.ParseISO(raw)
		if err != nil {
			httpx.WriteDetail(w, http.StatusUnprocessableEntity, "invalid since")
			return
		}
		since = &parsed
	}
	result, err := s.Sync.Pull(r.Context(), u.ID, since)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func parseBoolForm(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "true" || v == "1" || v == "yes"
}

func (s *Server) uploadVoucher(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := r.ParseMultipartForm(20 << 20); err != nil && err != http.ErrNotMultipart {
		httpx.WriteDetail(w, http.StatusBadRequest, err.Error())
		return
	}
	contentType := r.FormValue("content_type")
	if contentType == "" {
		contentType = "image/jpeg"
	}
	voucherID := r.FormValue("voucher_id")
	presign := parseBoolForm(r.FormValue("presign"))
	file, header, err := r.FormFile("file")
	if err != nil {
		file = nil
	}
	if file != nil {
		defer file.Close()
		if contentType == "image/jpeg" && header.Header.Get("Content-Type") != "" {
			contentType = header.Header.Get("Content-Type")
		}
	}
	var size int64 = -1
	if header != nil {
		size = header.Size
	}
	result, err := s.Voucher.Upload(r.Context(), u.ID, voucherID, contentType, presign, file, size)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (s *Server) extract(w http.ResponseWriter, r *http.Request, _ *store.User) {
	var body llm.ExtractRequest
	if err := decodeJSON(r, &body); err != nil {
		httpx.WriteDetail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if body.Mode == "" {
		httpx.WriteDetail(w, http.StatusUnprocessableEntity, "mode required")
		return
	}
	result, err := s.LLM.Extract(body)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (s *Server) batch(w http.ResponseWriter, r *http.Request, u *store.User) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		httpx.WriteDetail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	raw, _ := body["records"].([]any)
	items := records.ParseItems(raw)
	results, err := s.Records.CreateMany(r.Context(), u.ID, items)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	if s.Settings.LogtoWebhookSecret != "" {
		expected := "Bearer " + s.Settings.LogtoWebhookSecret
		if r.Header.Get("Authorization") != expected {
			httpx.WriteDetail(w, http.StatusUnauthorized, "Invalid webhook secret")
			return
		}
	}
	var payload map[string]any
	if err := decodeJSON(r, &payload); err != nil {
		httpx.WriteDetail(w, http.StatusBadRequest, err.Error())
		return
	}
	event := strAny(payload["event"], payload["type"])
	data, _ := payload["data"].(map[string]any)
	if data == nil {
		data, _ = payload["user"].(map[string]any)
	}
	userData := data
	if nested, ok := data["user"].(map[string]any); ok {
		userData = nested
	}
	sub := strAny(userData["id"], userData["sub"])
	email := strAny(userData["primaryEmail"], userData["email"])
	if sub == "" {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true, "reason": "no user id"})
		return
	}
	if strings.Contains(event, "User.Data.Deleted") || event == "User.Deleted" {
		if err := s.Users.ClearEmailBySub(r.Context(), sub); err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": true})
		return
	}
	claims := map[string]any{"sub": sub}
	if email != "" {
		claims["email"] = email
	}
	created, err := s.Users.ResolveOrCreate(r.Context(), claims)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "userId": created.ID, "event": event})
}

func strAny(values ...any) string {
	for _, v := range values {
		if v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if strings.TrimSpace(t) != "" {
				return t
			}
		case json.Number:
			return t.String()
		default:
			s := strings.TrimSpace(strings.TrimPrefix(strings.ReplaceAll(toString(t), "<nil>", ""), " "))
			if s != "" {
				return s
			}
		}
	}
	return ""
}

func toString(v any) string {
	b, _ := json.Marshal(v)
	s := string(b)
	if unq, err := strconv.Unquote(s); err == nil {
		return unq
	}
	return strings.Trim(s, `"`)
}
