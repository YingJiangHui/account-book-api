package voucher

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"account-book-api/internal/config"
	"account-book-api/internal/store"
	"account-book-api/internal/timex"
	"account-book-api/internal/ulid"

	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Service struct {
	Settings config.Settings
	Store    *store.Store
	client   *minio.Client
	public   *minio.Client
}

func New(settings config.Settings, st *store.Store) (*Service, error) {
	internal, err := newClient(settings.MinioEndpoint, settings)
	if err != nil {
		return nil, err
	}
	pub, err := newClient(settings.MinioPublicEndpoint, settings)
	if err != nil {
		return nil, err
	}
	return &Service{Settings: settings, Store: st, client: internal, public: pub}, nil
}

func newClient(endpoint string, settings config.Settings) (*minio.Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	secure := u.Scheme == "https"
	host := u.Host
	if host == "" {
		host = strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
	}
	lookup := minio.BucketLookupAuto
	if strings.Contains(host, "aliyuncs.com") {
		lookup = minio.BucketLookupPath
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	return minio.New(host, &minio.Options{
		Creds:        credentials.NewStaticV4(settings.MinioAccessKey, settings.MinioSecretKey, ""),
		Secure:       secure,
		Region:       settings.MinioRegion,
		BucketLookup: lookup,
		Transport:    transport,
	})
}

func (s *Service) EnsureBucket(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	exists, err := s.client.BucketExists(ctx, s.Settings.MinioBucket)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return s.client.MakeBucket(ctx, s.Settings.MinioBucket, minio.MakeBucketOptions{Region: s.Settings.MinioRegion})
}

func ObjectKey(userID, voucherID string) string {
	return userID + "/" + voucherID
}

type UploadResult struct {
	ID          string  `json:"id"`
	ObjectKey   string  `json:"objectKey"`
	UploadURL   *string `json:"uploadUrl"`
	ContentType string  `json:"contentType"`
}

func (s *Service) Upload(ctx context.Context, userID, voucherID, contentType string, presign bool, file io.Reader, size int64) (*UploadResult, error) {
	if err := s.EnsureBucket(ctx); err != nil {
		return nil, err
	}
	vid := strings.TrimSpace(voucherID)
	if vid == "" {
		vid = ulid.New()
	}
	if contentType == "" {
		contentType = "image/jpeg"
	}
	key := ObjectKey(userID, vid)
	var uploadURL *string
	if presign || file == nil {
		u, err := s.public.PresignedPutObject(ctx, s.Settings.MinioBucket, key, time.Hour)
		if err != nil {
			return nil, err
		}
		signed := u.String()
		uploadURL = &signed
	} else {
		_, err := s.client.PutObject(ctx, s.Settings.MinioBucket, key, file, size, minio.PutObjectOptions{ContentType: contentType})
		if err != nil {
			return nil, err
		}
	}

	now := timex.Now()
	var existingUser string
	err := s.Store.Pool.QueryRow(ctx, `SELECT user_id FROM vouchers WHERE id=$1`, vid).Scan(&existingUser)
	if err != nil && err != pgx.ErrNoRows {
		return nil, err
	}
	if err == nil && existingUser == userID {
		_, err = s.Store.Pool.Exec(ctx, `UPDATE vouchers SET object_key=$2, content_type=$3, updated_at=$4, deleted_at=NULL WHERE id=$1`, vid, key, contentType, now)
	} else {
		clocks := fmt.Sprintf(`{"object_key":"%s","content_type":"%s"}`, timex.FormatISO(now), timex.FormatISO(now))
		_, err = s.Store.Pool.Exec(ctx, `INSERT INTO vouchers (id, user_id, created_at, updated_at, deleted_at, object_key, content_type, field_clocks)
			VALUES ($1,$2,$3,$3,NULL,$4,$5,$6::jsonb)
			ON CONFLICT (id) DO UPDATE SET object_key=EXCLUDED.object_key, content_type=EXCLUDED.content_type, updated_at=EXCLUDED.updated_at, deleted_at=NULL
			WHERE vouchers.user_id = EXCLUDED.user_id`, vid, userID, now, key, contentType, clocks)
	}
	if err != nil {
		return nil, err
	}
	return &UploadResult{ID: vid, ObjectKey: key, UploadURL: uploadURL, ContentType: contentType}, nil
}
