package syncer

import (
	"encoding/json"
	"testing"
)

func TestParseAmountRejectsFloat(t *testing.T) {
	if _, err := parseAmount(12.5); err == nil {
		t.Fatal("expected float rejection")
	}
	if _, err := parseAmount(json.Number("12.50")); err == nil {
		t.Fatal("expected decimal json number rejection")
	}
	got, err := parseAmount("12.50")
	if err != nil {
		t.Fatal(err)
	}
	if got.StringFixed(2) != "12.50" {
		t.Fatalf("got %s", got.StringFixed(2))
	}
	got, err = parseAmount(json.Number("12"))
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "12" {
		t.Fatalf("got %s", got.String())
	}
}
