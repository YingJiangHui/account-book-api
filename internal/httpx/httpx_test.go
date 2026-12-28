package httpx

import "testing"

func TestCamelSnake(t *testing.T) {
	if ToCamel("theme_key") != "themeKey" {
		t.Fatal(ToCamel("theme_key"))
	}
	if ToSnake("overlayExploreId") != "overlay_explore_id" {
		t.Fatal(ToSnake("overlayExploreId"))
	}
}
