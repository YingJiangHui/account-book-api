package auth

import "testing"

func TestExtractEmail(t *testing.T) {
	if ExtractEmail(map[string]any{"email": "A@B.C"}) != "a@b.c" {
		t.Fatal("email lower")
	}
	if ExtractEmail(map[string]any{"emails": []any{"X@Y.Z"}}) != "x@y.z" {
		t.Fatal("emails list")
	}
}
