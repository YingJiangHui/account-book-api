package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Settings struct {
	AppEnv              string
	APIHost             string
	APIPort             int
	DatabaseURL         string
	CORSOrigins         []string
	LogtoEndpoint       string
	LogtoJWKSURL        string
	LogtoAudience       string
	LogtoIssuer         string
	LogtoWebhookSecret  string
	MinioEndpoint       string
	MinioPublicEndpoint string
	MinioAccessKey      string
	MinioSecretKey      string
	MinioBucket         string
	MinioRegion         string
	DeepseekAPIKey      string
	DeepseekBaseURL     string
	DeepseekModel       string
}

func Load() Settings {
	_ = godotenv.Load()
	_ = godotenv.Load(".env")

	port, _ := strconv.Atoi(env("API_PORT", "8013"))
	if port == 0 {
		port = 8013
	}

	return Settings{
		AppEnv:              env("APP_ENV", "development"),
		APIHost:             env("API_HOST", "0.0.0.0"),
		APIPort:             port,
		DatabaseURL:         NormalizeDatabaseURL(env("DATABASE_URL", "postgres://account:account@localhost:5434/account_book")),
		CORSOrigins:         splitCSV(env("CORS_ORIGINS", "http://localhost:3004,http://127.0.0.1:3004")),
		LogtoEndpoint:       strings.TrimRight(env("LOGTO_ENDPOINT", "http://localhost:3001"), "/"),
		LogtoJWKSURL:        env("LOGTO_JWKS_URL", ""),
		LogtoAudience:       env("LOGTO_AUDIENCE", "https://api.money.local"),
		LogtoIssuer:         env("LOGTO_ISSUER", ""),
		LogtoWebhookSecret:  env("LOGTO_WEBHOOK_SECRET", ""),
		MinioEndpoint:       env("MINIO_ENDPOINT", "http://localhost:9010"),
		MinioPublicEndpoint: env("MINIO_PUBLIC_ENDPOINT", "http://localhost:9010"),
		MinioAccessKey:      env("MINIO_ACCESS_KEY", "minioadmin"),
		MinioSecretKey:      env("MINIO_SECRET_KEY", "minioadmin"),
		MinioBucket:         env("MINIO_BUCKET", "vouchers"),
		MinioRegion:         env("MINIO_REGION", "us-east-1"),
		DeepseekAPIKey:      env("DEEPSEEK_API_KEY", ""),
		DeepseekBaseURL:     strings.TrimRight(env("DEEPSEEK_BASE_URL", "https://api.deepseek.com"), "/"),
		DeepseekModel:       env("DEEPSEEK_MODEL", "deepseek-flash"),
	}
}

func (s Settings) JWKSURL() string {
	if strings.TrimSpace(s.LogtoJWKSURL) != "" {
		return s.LogtoJWKSURL
	}
	return s.LogtoEndpoint + "/oidc/jwks"
}

func (s Settings) Issuer() string {
	if strings.TrimSpace(s.LogtoIssuer) != "" {
		return strings.TrimRight(s.LogtoIssuer, "/")
	}
	return s.LogtoEndpoint + "/oidc"
}

func (s Settings) Issuers() []string {
	primary := s.Issuer()
	aliases := []string{
		primary,
		strings.Replace(primary, "://localhost", "://127.0.0.1", 1),
		strings.Replace(primary, "://127.0.0.1", "://localhost", 1),
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(aliases))
	for _, item := range aliases {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func (s Settings) LogtoFetchEndpoint() string {
	endpoint := s.LogtoEndpoint
	if strings.Contains(endpoint, "://localhost") {
		return strings.Replace(endpoint, "://localhost", "://127.0.0.1", 1)
	}
	return endpoint
}

func NormalizeDatabaseURL(raw string) string {
	u := strings.TrimSpace(raw)
	u = strings.Replace(u, "postgresql+psycopg://", "postgres://", 1)
	u = strings.Replace(u, "postgresql://", "postgres://", 1)
	return u
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
