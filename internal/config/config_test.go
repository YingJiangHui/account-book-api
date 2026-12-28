package config

import "testing"

func TestNormalizeDatabaseURL(t *testing.T) {
	got := NormalizeDatabaseURL("postgresql+psycopg://account:account@localhost:5434/account_book")
	if got != "postgres://account:account@localhost:5434/account_book" {
		t.Fatalf("got %s", got)
	}
}

func TestIssuerAliases(t *testing.T) {
	s := Settings{LogtoEndpoint: "http://localhost:3001", LogtoIssuer: "http://localhost:3001/oidc"}
	issuers := s.Issuers()
	foundLocal, foundIP := false, false
	for _, item := range issuers {
		if item == "http://localhost:3001/oidc" {
			foundLocal = true
		}
		if item == "http://127.0.0.1:3001/oidc" {
			foundIP = true
		}
	}
	if !foundLocal || !foundIP {
		t.Fatalf("issuers = %v", issuers)
	}
}
